# 扩展平台验收与回归

扩展模块至少需要通过三层验证：

1. Provider 和通用 Engine 的白盒单元测试；
2. 使用开发 PostgreSQL 的状态、并发和数据关联集成测试；
3. 开发服务重启后的黑盒运行态检查。

## 普通测试

```bash
cd backend
go test ./...
go vet ./...
go test -race ./internal/extensions/... ./internal/jobs/...
```

未设置 `OPS_PLATFORM_TEST_DSN` 时，数据库集成测试会跳过，不影响普通单测。

## 开发 PostgreSQL 集成测试

`backend/internal/extensions/runtime/*integration_test.go` 使用开发数据库中已有的集群和告警规则，只在事务中创建带唯一后缀的临时作业/事件，测试结束后回滚；状态 claim 测试使用唯一状态键并清理状态行。不会调用邮件、Webhook 或真实用户邮箱接口。

```bash
cd backend
export OPS_PLATFORM_TEST_DSN='<backend/.env 中的 POSTGRES_DSN>'
go test ./internal/extensions/runtime -run 'TestPostgres(JobHealth|StateStore)' -count=1 -v
```

重点覆盖：

- 只关联有稳定 `array_display_id`/`job_id` 的作业，不使用 hostname 猜测 JobID；
- 只接受新鲜、活动且 `RUNNING` 的作业；
- 同一 `(cluster_id, job_id)` 并发 claim 只有一个成功；
- 重试时间和冷却时间跨 Store 实例持久化；
- 同一 `(cluster, user)` 的多个 Job 合并为一条逻辑通知；
- 临时测试数据回滚，不污染生产告警、作业和用户数据。

GPFS/OOM 的开发机切换检查还应确认：

- `storage_quota_alert` 和 `slurm_oom_risk_alert` 的配置类型为 `extension_evaluation`，Provider 分别为 `gpfs-storage-quota` 和 `slurm-oom-risk`；
- 首次扩展任务执行后，旧状态已导入 `extension_states`，且旧专用任务类型不在活动 Handler Registry 中；
- OOM 风险任务仍输出 `findings`，同一 JobID 的重复周期只增加 `cooldown`，不增加投递记录；
- GPFS 评估可以读取新鲜样本，但迁移后持续高于阈值的对象不会重复发送；
- 开发 webhook 测试通道的投递记录继续使用 `feishu-webhook`，邮件通道仍由公共通知适配器执行固定开发收件人/正式邮箱 Connector 规则。

## 服务运行态检查

```bash
curl -fsS http://127.0.0.1:8080/health

docker exec ops-postgres psql -U ops -d ops_platform -P pager=off \
  -c "SELECT key,status,run_count,fail_count,last_message,last_error FROM scheduled_task_states WHERE key IN ('job_health_alert','storage_quota_alert','slurm_oom_risk_alert');" \
  -c "SELECT extension_key,rule_key,count(*) FROM extension_states GROUP BY extension_key,rule_key ORDER BY extension_key,rule_key;"
```

确认三个任务为 `success`，且失败计数没有因扩展运行时增加；GPFS/OOM 的 `last_message` 应以 `extension=... findings=...` 开头。真实告警发送还需要在不误发真实用户的前提下启用开发测试通道；没有 `firing` 数据时，`findings=0` 只能证明无告警路径正常，不能替代通知发送验收。

## 真实环境 Shadow 统计与切换准入

启用任务配置中的 `shadow.enabled=true` 后，每次条件、状态和通知 shadow 完成一轮比较，都会向 `extension_shadow_validations` 追加按 cluster 的贡献记录。该表与 `extension_states` 分离：前者用于历史统计，后者仍用于恢复当前 shadow 状态。因此服务重启不会丢失状态，历史统计也不会因为同一个对象的下一次评估而被覆盖。

### 当前一次 GPFS `extension_evaluation` 的真实执行顺序

当前实现的实际顺序如下。这里的“legacy”是仍然负责真实 State/Notification 的旧 Provider 结果；Shadow 只读同一轮数据快照并写入独立的 shadow 命名空间。

```text
兼容状态迁移（只在需要时导入旧状态）
  -> PrepareRequest / 复用同一份数据源查询缓存
  -> legacy Provider Evaluate
  -> Provider Observe
  -> Rule Engine Evaluate
  -> 条件/Rule Shadow 比较与持久化
  -> State Shadow 读取活动 State 和 state-shadow，计算虚拟状态迁移
  -> Notification Shadow 根据两侧“是否允许通知”生成计划并持久化
  -> extension_shadow_validations 汇总持久化
  -> legacy NotifyResult
       -> Observe 活动 State
       -> ClaimNotification（行锁、lease、cooldown、next_retry_at 判断）
       -> legacy NotificationFormatter
       -> NotificationSender / Webhook
       -> 成功：MarkNotificationSucceeded
          失败：MarkNotificationFailed
```

Shadow 的三个比较点都发生在 `legacy NotifyResult` 之前，并明确标记为
`comparison_phase=pre_send`：

- Rule comparison：Provider 的 legacy result 与 Observation/Rule result 比较；
- State comparison：读取活动 State，但不 claim，计算 legacy 决策与 virtual shadow 决策；
- Notification plan comparison：调用 formatter 生成计划，但不调用 Sender，也不解析真实收件人。

State Shadow 现在在活动 State 的同一 pre-send 边界上生成两侧决策：
`pre_send_state.legacy` 与 `pre_send_state.shadow`。它不会因为本轮尚未发送就
写入假设成功的通知时间。为保留生命周期诊断能力，若通知成功时虚拟状态会如何变化，
仍单独保存为 `projected_post_send_state`，但该字段不参与本轮
`STATE_TRANSITION_MISMATCH` 或 `COOLDOWN_MISMATCH`。

Notification Shadow 使用同一份 State Shadow 的 pre-send 字段生成两侧计划，比较
`should_notify`、完整对象集合、dedup identity、收件人、模板和抑制信息。它不会使用
projected 状态提前进入 cooldown。因此本轮等价比较不再混入“假设发送成功”的结果；旧表中
标记为 `legacy_mixed` 的历史记录仍保留，但不会被当作当前 pre-send gate 的输入。

### Shadow 的三类语义

#### A. Decision / Rule equivalence

这一层只比较不依赖外部发送副作用的事实和决策：

- Observation、source timestamp、data quality；
- 对象身份、`quota_scope`、filesystem、fileset；
- threshold result、`should_fire`、恢复条件和 `should_rearm`；
- dedup dimension/key；
- 在相同 pre-send 输入下的理论 `should_notify`；
- 按 `(cluster,user)` 生成的理论 recipient、group、template 和对象集合。

这一层是严格等价项。当前已有的 `RULE_RESULT_MISMATCH`、对象身份/集合、`DEDUP_MISMATCH`、数据质量和时间比较属于这里，但通知计划必须使用同一阶段的输入，不能把后续发送结果混入。

#### B. Pre-send state equivalence

这一层比较同一个 `compared_at` 时刻、真实发送动作发生前的两套状态决策：

```text
legacy pre-send state/claim decision
              vs
shadow pre-send state/claim decision
```

比较字段应明确包含 `previous_state`、`next_state`、`should_notify`、cooldown boundary、dedup key、rearm decision 和 transition reason。Shadow 为后续生命周期保存的“假设发送成功后的 projected state”必须单独存放，不能写入本轮用于比较的 `shadow_next_state` 后再与 legacy 发送前状态比较。

当前持久化 State Shadow 同时保留兼容用的扁平字段和明确的
`pre_send_state`/`projected_post_send_state` 嵌套字段；扁平
`shadow_next_state`、`shadow_should_notify` 和 `shadow_cooldown_until` 表示
pre-send 比较值。历史 mixed-phase 数据不删除，而是通过 `comparison_phase` 显式排除出
当前阶段比较。

#### C. Notification side-effect / outcome

这一层只记录真实副作用，不伪装成 Rule mismatch：

- preparation success/failure；
- 是否调用 Sender；
- channel、HTTP status、provider error、delivery id；
- success/failure；
- `last_notification_at`、`next_retry_at`、notification sequence/retry result；
- 是否出现重复 fingerprint。

`alert_notification_deliveries` 仍保存实际 channel、fingerprint、status、HTTP response、error
和时间；`extension_states` 仍保存成功时间、下一次重试时间、错误和 delivery id。现在每个
扩展通知计划的 preparation、Sender 调用、delivery 状态、provider/HTTP 信息以及发送后
State 快照还会追加到 `extension_notification_outcomes`，并带有
`comparison_phase`。该表只做诊断，不改变旧活动 State/Notification。

### 本轮最小改造（仍只 Shadow，不切换）

不重写 Provider、Rule Engine 或通知系统，保留现有表和兼容字段，分三步做最小调整：

1. State/Notification Shadow 记录明确保存 `comparison_phase=pre_send`，并把
   projected post-send 字段与 pre-send 比较字段分开；历史 mismatch 继续保留。
2. State Shadow 的 pre-send preview 以活动 State 为边界，projected outcome 仅用于诊断，
   不参与当前等价 mismatch。
3. 实际通知 outcome 追加到独立表，记录 preparation、sender、HTTP/provider、
   success/failure、retry 和 delivery id。失败只进入 side-effect failure，不转化为
   Rule/Observation mismatch。

当前仍保持保守策略；不删除历史 mismatch，不重置 State，不把真实发送失败标成成功。

### Node Risk Shadow 运行观测

Node Risk 的实时诊断不再只依赖 `extension_states` 的最新快照。每次现有
`slurm-oom-risk` `extension_evaluation` 执行会向独立的
`extension_shadow_supplement_observations` 追加四类只读记录：

- `execution_cycle`：本次 supplement 的执行结果、数据质量和任务结果；
- `incident_cycle`：每个节点 Incident 的当前快照以及 `created`、`continued`、
  `closed_d2_recovered`、`reopened` 等生命周期迁移；
- `node_telemetry`：每轮可靠或部分可靠的节点遥测快照，包括当前内存、10 分钟变化、
  运行中作业和可选的 `vmstat_oom_kill` 计数；该记录只用于跨周期概率节点 OOM 关联，
  不会推进 Incident 状态；
- `oom_validation`：新发现的 Slurm `OUT_OF_MEMORY`，以及节点
  `node_ext_node_vmstat_oom_kill` 计数跨周期增加时生成的
  `probable_node_oom` 关联记录。

该表是诊断历史，不是 State Store；写入失败只记录诊断错误，不改变 Critical 条件、D2、
Notification、Sender 或 production execution mode。数据由现有 5 分钟任务产生，不增加第二个
Scheduler，也不主动触发任务。

只读接口：

```text
GET /api/v1/system/extensions/slurm-oom-risk/shadow-diagnostics
```

返回最近 14 天的最近 Incident、关闭/重开历史、OOM 验证记录和 24h/7d/14d 汇总。详情页的
Node Risk Shadow 诊断视图消费该接口；Critical 仍以当前节点使用率至少 90% 且 10 分钟上升至少
5 个百分点为准，Predictive 不产生普通用户通知。

注意事项：5 分钟轮询无法稳定提前捕获极快速的内存耗尽；accounting 的
`end_observed_at` 不是 kernel OOM 精确时间；`vmstat_oom_kill` 是节点级证据，不能直接归因
某个 Job；`contributor_jobs` 仅用于解释和诊断，不表示责任认定。`probable_node_oom` 只有在
计数器有连续观测并发生增量时才会生成，数据缺失时不猜测事件。

### `retry_interval_seconds` 的准确语义

`retry_interval_seconds` 是“失败后最早允许下一次 claim 的时间间隔”，不是独立的调度周期，也不会在间隔到达时主动启动任务。

失败时，Engine 写入：

```text
next_retry_at = 当前评估时间 + retry_interval_seconds
```

后续任务执行时，`ClaimNotification` 在 `next_retry_at` 之前跳过 claim；达到时间后才允许再次 claim。成功会写入 `last_notification_at`、清空 `next_retry_at` 和 `last_error`；失败则继续保留 retry 状态。

GPFS/OOM Provider 会优先复用 `extension_states.data.pending_notification_idempotency_key`；迁移期没有该字段时，再使用失败观察中保存的 `dedup_key`。因此同一次未成功通知的下一次重试应沿用相同的 finding/delivery fingerprint。State 中的 notification sequence 会在 claim 时增长，用于 claim/尝试计数，不应被误读为已经成功发送。

GPFS 当前配置是 `retry_interval_seconds=900`，但任务调度周期是 `interval_seconds=21600`。因此实际重试时间是：

```text
最早允许时间 + 下一次实际任务执行时间
```

当前没有独立的 15 分钟重试 worker。配置名称容易被误解为“15 分钟自动重试”，建议后续将文档和配置说明明确写成 `minimum_retry_delay_seconds`，或增加独立的 `retry_scheduler_interval_seconds`；本阶段不改变现有生产调度机制。
实际发送结果和 `last_notification_at`、`next_retry_at`、`last_error` 会同时写入
`extension_notification_outcomes` 供验证。

## 可回滚执行模式闸门（当前默认 legacy）

每个 `extension_evaluation` scheduled task 的配置包含 `execution_mode`：

| 模式 | 条件计算 | 活动 `extension_states` | 真实 Notification Sender |
| --- | --- | --- | --- |
| `legacy` | 现有 Provider 结果 | 现有 legacy Runtime | 现有 production path |
| `shadow` | legacy + Observation/Rule comparison | 只写独立 shadow 命名空间 | 不调用 |
| `active` | Rule Result 驱动；legacy Provider 只读对比 | 仍使用同一 `extension_states` | 仍使用现有 production path |

`execution_mode` 属于调度绑定，不是 Extension Definition identity。省略时归一化为
`legacy`，因此升级或新增配置不会自动接管状态和通知。GPFS/OOM 的当前配置显式保存为
`legacy`；本阶段不执行切换。

active 模式只有在同一轮 `pre_send` 的 Rule、State、Notification plan shadow 均可用且
无 mismatch、partial/query failure 或 shadow error 时才允许调用公共 Runtime。Rule/State
决定是否发送，legacy Finding 只作为已经比对过的兼容证据和生产 fingerprint 载体，不能把
`shadow:` fingerprint 送入真实 Sender。成功/失败仍通过现有 State Store 更新
`last_notification_at`、`next_retry_at`、notification sequence 和 pending retry，不重建或
重置 cooldown。

模式切换通过管理员 API `PUT /api/v1/system/extensions/:key/mode` 完成并写审计摘要。
任务运行、调度器 claim、活动通知 claim 或 pending retry 存在时拒绝切换；必须先等待该
执行/投递生命周期收敛。切换只修改现有 task 配置，不增加 Scheduler、State Store 或
Notification Store。回滚即将同一 task 的模式改回 `legacy`，不会删除 active 状态；因为
两种模式共用同一状态行和生产 fingerprint，last notification/cooldown/retry 可以连续。

当前调度器仍假设开发/目标环境只有一个 Scheduler owner。单进程内，调度入队 reservation
与 mode mutation 共用配置锁，避免切换检查通过后又启动旧配置；多实例部署前仍需补充
Scheduler owner/lease 约束，本阶段不引入分布式调度重构。

### 建议的切换 Gate（暂不执行）

切换前至少需要同时满足以下条件：

| Gate | 要求 | 语义 |
| --- | --- | --- |
| Rule equivalence | 100% | Rule/Observation 结果、对象身份、阈值和 dedup 一致 |
| Observation/data quality | mismatch=0 | 没有未解释的数据质量或时间差异 |
| quota scope | mismatch=0 | filesystem/fileset scope 语义一致 |
| Pre-send State | mismatch=0 | 同阶段状态、rearm、cooldown、should_notify 一致 |
| Pre-send Notification plan | mismatch=0 | 理论分组、收件人、模板、对象集合一致 |
| Preparation | unexpected failure=0 | 通知准备失败必须为 0 |
| Sender | 单独统计且 unexpected failure=0 | 不能并入 Rule mismatch，但仍阻止切换 |
| Duplicate | 0 | 不允许重复 fingerprint/重复成功通知 |
| Retry convergence | 通过 | 失败可重试，成功后状态正确收敛 |

Gate 只使用 `comparison_phase=pre_send` 的 Shadow 汇总计算；旧 `legacy_mixed` 行会在
响应中保留并计入 `excluded_non_comparable_rows`，不作为当前 pre-send mismatch 直接计入，
但也不能被误认为新阶段已有样本。通知副作用是独立 Gate：准备失败、Sender 失败、重复
delivery 和到期未收敛的 retry 都会阻断 `eligible`，但不会改变 Rule/State mismatch 计数。

该 Gate 不代表自动切换。当前活动 State、legacy Provider 和真实 Notification 仍保持不变。

只读统计接口为：

```bash
curl -fsS -H "Authorization: Bearer <token>" \
  'http://127.0.0.1:8080/api/v1/monitoring/shadow-validation?since=2026-09-14T00:00:00Z&extension_key=slurm-oom-risk'
```

响应包含两部分：

- `items` 按 `(extension_key, cluster_id, comparison_phase)` 汇总 `evaluation_count`、`object_count`、`rule_match_count`、`shadow_error_count`、`legacy_error_count`、`partial_data_count`、`query_failure_count`，以及完整的 `mismatch_counts`。同时提供 `hard_mismatch_counts`（硬逻辑等价项）、`quality_mismatch_counts`（运行/数据质量项）和 `other_mismatch_counts`（当前通知模板/抑制差异）；`cluster_id=0` 表示数据无法安全归属到具体集群，不能在验收时忽略。
- `mismatches` 将 `mismatch_counts` 展开为 `(extension_key, cluster_id, comparison_phase, mismatch_type, class, count)`，`class` 为 `hard_logic`、`runtime_quality` 或 `other`，便于 SQL、监控或报表直接消费。
- `notification_outcomes` 按 `(extension_key, cluster_id, comparison_phase)` 汇总准备失败、Sender 失败、成功 delivery、待重试、未收敛 retry 和重复 delivery。

当前稳定分类包括：

```text
RULE_RESULT_MISMATCH
OBJECT_SET_MISMATCH
STATE_TRANSITION_MISMATCH
COOLDOWN_MISMATCH
DEDUP_MISMATCH
GROUPING_MISMATCH
RECIPIENT_MISMATCH
QUOTA_SCOPE_MISMATCH
DATA_QUALITY_MISMATCH
TIMESTAMP_MISMATCH
TEMPLATE_MISMATCH
SUPPRESSION_MISMATCH
```

`gate` 是切换检查结果，不会自动切换活动链路。`items`、`mismatches` 和
`notification_outcomes` 仍然是请求时间范围内的完整历史统计，不会因为 Gate
窗口而删除或修改历史记录。

当前 Gate 使用每个 `(extension_key, cluster_id, comparison_phase=pre_send)`
最近 3 个不同 `compared_at` 执行周期作为健康窗口。每个窗口必须完整，且最近
3 个周期全部满足以下条件：

- Rule、Object Set、State、Cooldown、Dedup、Grouping、Recipient、Quota Scope
  以及其他通知计划 mismatch 均为 0；
- `partial_data_count`、`query_failure_count`、shadow error 和 legacy error 均为 0；
- 最近周期不能超过根据该扩展最近实际执行间隔推导出的 freshness 边界。

少于 3 个周期返回 `INSUFFICIENT_HEALTHY_WINDOW` 并阻塞；最近周期过旧返回
`STALE_SHADOW_DATA` 并阻塞。硬逻辑 mismatch 仍然严格阻塞，只是不再被更早、
已经落出当前健康窗口的历史记录永久阻塞。

Notification Outcome 只使用健康窗口内每个 fingerprint 的最新结果判断当前
失败。失败后已经成功的 retry 仍保留在历史 outcome 中，但不再阻塞当前 Gate；
当前 pending 或未收敛 retry、当前 preparation/sender failure 和重复 delivery
仍会阻塞。

`gate` 响应中的 `health_window` 提供 `required_cycles`、各集群的
`observed_cycles`、`healthy_cycles`、窗口起止时间和 stale 状态。当前窗口的
计数位于 `current_mismatch_counts`、`current_partial_data_count` 和
`current_query_failure_count`；不要用历史 `items` 的总计数代替这些字段。

活动链路准入至少要求以下核心类别为 0（对象集合也必须一致）：

```text
RULE_RESULT_MISMATCH
OBJECT_SET_MISMATCH
STATE_TRANSITION_MISMATCH
COOLDOWN_MISMATCH
DEDUP_MISMATCH
GROUPING_MISMATCH
RECIPIENT_MISMATCH
```

接口的 `eligible` 还会在当前健康窗口存在其它 mismatch、shadow/legacy 错误、
partial 数据或 Prometheus 查询失败时保持 `false`。`DATA_QUALITY_MISMATCH` 和
`TIMESTAMP_MISMATCH` 会单独出现在 `data_review_required`，必须逐条确认是数据源
差异还是实现问题；不能用“数据不完整”作为永久忽略理由。历史记录仍可通过同一
接口的 `items` 和 `mismatches` 查询。

聚合发现异常后，用对象级 shadow 状态查看具体证据，不要只看计数：

```sql
SELECT cluster_id, object_type, object_key,
       data->'mismatch_categories' AS mismatch_categories,
       data->'mismatch_reasons' AS mismatch_reasons,
       data->'legacy_quality' AS legacy_quality,
       data->'data_quality' AS data_quality,
       data->'legacy_observed_at' AS legacy_observed_at,
       data->'rule_source_timestamp' AS rule_source_timestamp
  FROM extension_states
 WHERE extension_key = 'slurm-oom-risk.shadow'
   AND data->'mismatch_categories' ?| ARRAY['DATA_QUALITY_MISMATCH','TIMESTAMP_MISMATCH']
 ORDER BY cluster_id, updated_at DESC;
```

真实部署期间至少按以下清单观察两个 extension：

- GPFS：低于 80% 到达/超过 80%、持续高位、重新低于 80% rearm、7 天内再次超过阈值、7 天后再次触发；确认实际收件人保护逻辑不变。
- OOM：首次风险、持续多轮、风险解除、作业结束、多节点 Job、array job、同一 `(cluster,user)` 多 Job 聚合、partial 数据、单条和多条 Prometheus 查询失败；确认 Job 身份使用 `cluster_id + job_id`，array 的内部任务号不会拆成额外告警对象。
- 运行时：重启服务后继续使用原 shadow 状态；并发/多实例只允许一个活动 claim，不应制造额外状态或通知 mismatch；执行 retention 后活动状态和 claim 仍存在，只有过期 shadow 状态及历史汇总被清理。

在准入门槛满足前，必须保持旧 Provider 判断、旧活动状态、旧真实通知和开发/正式收件人保护逻辑不变。该接口只提供证据，不执行切换。

### Slurm Node Risk Shadow 检查

OOM Provider 的节点级预测结果不进入本阶段的 Finding 或 Sender。它随同一个
`extension_evaluation` 周期写入 `extension_states` 的 Shadow namespace，规则键为
`slurm-node-risk`、对象类型为 `slurm_node_incident`。详情接口
`GET /api/v1/system/extensions/slurm-oom-risk/shadow-state` 的 `supplements` 集合
提供最近的节点 Incident 快照；其中 `supplement_data.node_risk` 包含 Predictive/
Critical、10 分钟百分点变化、affected jobs/users、contributor jobs、D2 transition、
理论 notification plan 和数据质量，`notification_batches` 提供按 `(cluster,user)`
的 Critical 理论批次。

本阶段检查时应确认：

- `notification_plan.delivery=shadow_only`，没有对应的 Sender/Outcome 投递记录；
- `predictive` 命中只产生诊断和 Incident 状态，不产生普通用户通知批次；
- `critical` 只在当前使用率至少 90% 且 10 分钟上升至少 5 个百分点时成立；
- audience 是可靠 RUNNING Job 的全部用户，`contributor_jobs` 不缩小 audience；
- 同一 Incident 的 `notified_users` 不重复增长，两个无风险周期且节点曾低于 80% 后才关闭；
- 节点查询不完整时不把缺失样本推断为恢复，不能推进 D2 或产生可靠通知对象。

该 supplement 复用现有 `extension_states`，不新增第二套状态库；其状态读取/写入失败
只阻塞 Node Risk Shadow 诊断，不应关闭既有 OOM legacy/active Finding 和 Notification
路径。5 分钟轮询和 accounting 时间锚点的已知限制记录在扩展架构文档中。
