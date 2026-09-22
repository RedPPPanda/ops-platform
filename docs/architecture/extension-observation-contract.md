# 扩展 Observation 与 Capability 契约

> 状态：第一阶段已实现公共契约、Capability API、GPFS/OOM 的标准 Observation 输出，以及只支持扁平条件组合的最小 Rule Engine。第二阶段已增加条件、State Engine、Notification 的持久化 shadow evaluation；它们只比较旧链路与公共模型，不改变活动告警链路。公共运行时切换和前端规则编辑器尚未切换到这条新链路。
>
> 日期：2026-09-14

## 目标和边界

这一阶段先统一“扩展能提供什么数据”，不提前实现完整规则 DSL，也不改变现有 GPFS/OOM 的告警判断、状态、冷却、PromQL 或通知链路。

当前职责边界为：

```text
Provider       -> 读取领域数据，输出标准 Observation 和 Capability
Rule Engine    -> 只负责当前版本的扁平条件比较和对象级条件组合
State Engine   -> 负责触发/恢复、去重、冷却和持久化
Runtime        -> 继续负责调度、并发、claim、lease 和 retry
Notification   -> 继续负责聚合、模板、收件人解析和发送
```

Provider 是后端实现概念。前端不需要先选择 Provider 专属表单；后续公共规则编辑器应直接按对象、指标和条件消费 Capability API。响应中的 `provider_key` 只用于后端追踪和诊断。

## Observation 时间语义

标准结构位于 `backend/internal/extensions/observation.go`，包含：

| 字段 | 语义 |
| --- | --- |
| `object_type` | 平台稳定的对象类型，例如 `gpfs_user_quota`、`slurm_job`。 |
| `object_identity.key` | 有界、确定性的对象 key，用于关联和后续状态键。 |
| `object_identity.fields` | 构成身份的原始字段，用于展示、过滤和迁移；不能只依赖显示名称。 |
| `metric_key` | Capability 中声明的指标 key。 |
| `value` | 一个标量值；第一版支持 number、string、boolean，并拒绝 NaN/Inf。 |
| `dimensions` | 对象上下文和分组字段，例如 user、node、partition；它不是身份的替代品。 |
| `source_timestamp` | 数据实际对应的时间。原始采样使用采样时间；窗口/派生值使用窗口内最后一个可靠样本或 Provider 明确声明的窗口边界。 |
| `observed_at` | Provider 获取数据并生成 Observation 的时间。它不能覆盖或替代 `source_timestamp`。 |
| `data_quality` | 当前 Observation 是否可用，以及必要的错误码/范围说明。查询整体质量另外保存在 `ObservationResult.Quality`。 |

两种时间都序列化为 UTC，但不要求 `observed_at >= source_timestamp`，因为源端时钟和处理链路可能存在小幅偏差。后续 `max_age`、窗口完整性、持续时间和恢复状态必须基于 `source_timestamp`；Provider 获取延迟只能通过 `observed_at - source_timestamp` 另外观察。一次 Evaluation 还会生成 `evaluation_id`、`evaluated_at` 和 `snapshot_cutoff`，旧链路与公共 Shadow 必须使用同一快照边界；`source_timestamp`、状态/事件时间和通知时间不因数值接近而互相替代。

## 当前两类 Provider 的身份和指标

### GPFS 用户配额

对象类型为 `gpfs_user_quota`。身份由 `ObjectDescriptor.IdentityFields` 明确声明，沿用当前归档数据和告警状态的粒度：

```text
cluster_id + filesystem + fileset + user
```

其中 `user` 当前来自 `object_type=user` 数据的 `object_name`。`quota_scope` 必须由 GPFS exporter 明确提供，当前取值为 `filesystem` 或 `fileset`；平台据此区分配额范围，不再从 `fileset` 是否为空反推范围。对 hanhai25，`quota_scope=filesystem` 且 `fileset` 为空是合法的 filesystem-level quota；空值不是 `root`，也不是需要补齐的缺失值。`fileset` 仍作为 identity 的显式组件，因此 filesystem-level quota（空值）与命名 fileset quota（例如 `home`）不会共享状态。标准 `object_identity.key` 由公共 `NewObjectIdentity` 按描述器声明顺序、带类型标记的规范字段列表计算 SHA-256，不依赖 map 遍历顺序，也不依赖任意分隔符拼接；原始身份字段仍完整保存在 `object_identity.fields`。来源时间使用已有归档样本的 `last_collected_at`（数据源缺失时由现有适配器使用 `observed_at`），Provider 生成时间使用本次 Observation 请求的 `now`。

GPFS 用户配额的 `block_limit_bytes=0` 需要与采集缺失区分：它表示来源明确报告没有块硬限额，不能计算基于硬限额的使用率，因此该样本不进入 GPFS usage-ratio 规则评估，也不创建告警状态或通知。数据源会在查询统计中记录 `not_applicable` 及 `not_applicable_reason=unbounded_block_limit`，但不会将其标记为 `partial`。只有本应存在但缺失、非法或过期的数据才进入 `partial`。

有限且非负的 `block_usage_ratio` 即使大于 `1`，也表示实际使用量超过硬限额，是合法的业务风险状态，不得转换为 data quality error。对无效、缺失或过期样本，适配器必须保留能够确定的 `cluster_id`，并将 `partial` quality 限定在对应 cluster；只有无法可靠归属 cluster 的样本才使用 unlocalized scope 并 fail-closed。单个 cluster 的局部数据问题不得污染其他 cluster。

当前声明并实际输出的指标为：

- `gpfs_usage_ratio`：比例值，现有告警的 `>= 0.8` 语义可以无变化映射到它；
- `gpfs_usage_percent`：同一真实数据的百分比表示，供公共编辑器使用 `>= 80`；
- `gpfs_used_bytes`；
- `gpfs_quota_bytes`；
- `gpfs_limit_bytes`。

没有数据的可选字段不会被补成默认值，也不会伪造 Observation。

### Slurm OOM Risk

对象类型为 `slurm_job`，身份为：

```text
cluster_id + job_id
```

这里的 `job_id` 是当前 PromQL 适配器归一化后的展示 JobID。标准 key 由公共 `NewObjectIdentity` 根据 `cluster_id + job_id` 计算稳定 hash；内部 array task ID 继续保留在 `internal_job_id` 维度中，不参与 Job 对象身份，不改变现有 `array_display_id` 语义。

当前 OOM Provider 仍然执行现有六条 PromQL、10 分钟趋势窗口、未来 40 分钟预测、节点使用率大于 60%、覆盖完整性、RUNNING 和持续增长判断。标准输出只是把这条已有判断产生的结果提供为：

- `oom_risk_detected`：Provider 已完成完整风险判断后的派生布尔指标，仅作为迁移期兼容/基准指标；
- `job_state`：由现有 running-state 查询确认的 `RUNNING`；
- `oom_job_memory_growth_positive`：Provider 根据现有 10 分钟 `deriv(...) > 0` 风险结果输出的必要业务派生指标；
- `oom_node_forecast_exceeds_available`：Provider 根据现有节点整体预测需求超过可用内存的风险谓词输出的必要业务派生指标；
- `memory_current_bytes`；
- `memory_predicted_growth_bytes`；
- `memory_predicted_bytes`：在已有当前内存和预测增长都有效时计算；
- `node_memory_usage_percent`；
- `node_memory_available_bytes`。

`oom_risk_detected`、两个 OOM 业务派生指标和节点事实指标使用风险查询结果对应的源时间；`job_state` 使用 running-state 查询自身返回的源时间。若旧适配器没有提供 running-state 时间戳，Provider 会跳过该 Observation 并记录 partial quality，不把另一条查询的时间戳冒充它的来源时间。

迁移期间 `oom_risk_detected` 的定位是旧完整算法结果的兼容/基准指标，不是最终公共规则模型的核心指标。当前 OOM `RuleDefinition` 使用 `job_state == RUNNING`、节点内存使用率大于 60%、节点预测需求超过可用内存、作业内存增长趋势为正四个业务条件；Provider 仍负责六条 PromQL、窗口、预测和数据关联。shadow 结果会同时保存 `legacy_result`、`rule_result`、对象身份、Observation 时间/质量和 mismatch 原因。

当前数据源没有可靠提供的 `memory_limit_bytes` 或作业自身内存使用率，不会在 Capability 中虚构声明。它们将来只有在 Provider 能从真实数据源提供时才加入。

OOM 的窗口覆盖不足、指标缺失、查询失败和时间序列异常继续由现有适配器写入查询整体的 `DataQuality`，不会为了构造一条风险 Observation 而猜测缺失值。

### Job Health（迁移期）

Job Health 使用同一套 `slurm_job` 对象契约。对象身份由
`cluster_id + display_job_id` 构成：普通作业的 `display_job_id` 等于内部
`job_id`，数组作业优先使用 exporter 提供的 `array_display_id`；内部 Slurm
任务号仅保留为 `internal_job_id` 维度和 Prometheus 关联字段。数组兄弟任务
（例如 `1184371_1` 与 `1184371_4`）不能共享状态、历史样本或 dedup key。

历史资源回填对普通作业使用 `job_id` 精确 selector，对数组作业使用
`array_display_id` 精确 selector，并保留内部 job selector 作为已知身份的精确
关联。selector 通过 token 级替换生成，不使用模糊正则，也不会把
`internal_job_id`、`array_job_id` 等相关字段改写成错误的 label。样本写入时保留
display/internal/array identity，后续查询按同一 canonical identity 过滤。历史回填
样本的业务时间仍属于作业运行区间，因此即使 accounting 最终状态已经是
`COMPLETED`/`FAILED`，样本状态也记录为 `RUNNING`（最终状态保留在
`backfill.final_state` 证据字段），避免被运行态窗口查询错误排除。

`missing`、`partial`、`stale`、`query_failure` 和 `identity_mismatch` 不得转换成
CPU、内存或进程数为零。只有源端明确返回的数值零才记录为
`observed_zero`。没有足够覆盖或质量证明的闲置窗口返回 `not_evaluable`，不会
生成 `idle=true`。历史上没有质量 provenance 的旧 synthetic-zero 行不会阻止回填，
也不会作为公共 Job Health 规则的有效证据；原始历史行仍保留可查询。

Job Health 的公共 Shadow 目前输出两条独立 `RuleDefinition`，而不是把整个业务
规则藏在 Provider 的 `idle=true` 布尔值中：

- `job-health-idle-window-ratio`：`job_running`、运行时长、闲置比例、最小样本数和
  窗口覆盖率的扁平 AND 条件；窗口样本、coverage 和持续超额时长由 Provider 作为
  必要的派生 Observation 提供。
- `job-health-overloaded-sustained`：`job_running`、`job_health_status` 和持续时长
  的扁平 AND 条件。

公共 Rule Engine、State/Cooldown/Dedup、Notification formatter 和 Shadow 负责
各自职责。旧 `AlertRule`/`AlertEvent` 评估器、旧状态和真实通知在迁移期继续保留；
Job Health 只通过 `shadow.enabled=true` 运行公共 Observation/Rule/State/Notification
比较，不 claim 活动通知、不发送邮件，也不改变 OOM、GPFS 或 Node Risk 链路。只有
公共 Shadow 在独立执行周期上证明对象、规则、数据质量、状态、冷却、去重、聚合和
通知计划一致后，才允许另行评估切换。

## Capability API

已增加只读接口：

```text
GET /api/v1/monitoring/capabilities
```

它返回公共契约版本，以及每个已实现 `CapabilityProvider` 的对象和指标描述。`MetricDescriptor` 当前只描述值类型、单位、比较运算、可用聚合、维度、筛选和分组能力；没有要求 Rule Engine 一次性实现 `all/any/not`、指标间比较、复杂 relation 或其他 DSL 能力。

`AdvancedParameterDescriptor` 只是 Provider 内部参数的声明位置，第一版不由 Rule Engine 解释，也不让普通用户把 OOM 的预测窗口等实现细节误认为公共条件字段。

## 最小 RuleDefinition 与 Rule Engine

`backend/internal/extensions/rule.go` 定义了公共 `RuleDefinition`，保留名称、启用状态、作用范围、执行周期、条件、恢复条件、持续时间、冷却、去重维度、数据新鲜度和通知元数据。第一版实际执行范围刻意收窄为：

- 一个对象类型；
- 一个或多个独立指标条件；
- 一个比较运算符（`<`、`<=`、`==`、`!=`、`>=`、`>`）；
- 一个标量比较值；
- 可选 `max_age_seconds`，且基于 `source_timestamp` 判断。

多个条件在 v1 中采用同一对象上的隐式 AND；重复 Observation 只用于满足同一条件，不实现 all/any/not、指标间关系、聚合表达式或通用 DSL。`for_seconds`、`recovery`、`cooldown_seconds` 和 `dedup_by` 由 State Engine 负责。GPFS 使用 `gpfs_usage_ratio >= threshold_ratio` 和 `< threshold_ratio` 恢复条件；OOM 使用 Provider 事实/必要派生指标表达业务条件，`oom_risk_detected` 不参与正式 RuleDefinition。

## 第二阶段 Shadow Evaluation

启用任务配置中的：

```json
"shadow": { "enabled": true }
```

每次执行先建立 `evaluation_id`、`evaluated_at` 和 `snapshot_cutoff`。旧 Provider finding、Observation、Rule、State Shadow 和 Notification Plan 都以该快照边界比较；资源 `source_timestamp`、状态/事件时间和通知时间保持各自语义，不能直接互相相等比较。Job Health 的 legacy Finding 还携带本次读取到的 JobCurrent 上下文，通知格式化不会再用稍后刷新的可变 current 行替换本轮对象。只有旧路径结果进入现有 State/Notification 链路；Rule Engine 结果不会 claim、发信或改变活动状态。比较结果通过现有 `extension_states` 持久化，但使用 `<extension_key>.shadow` 命名空间，因此不会和活动告警状态混用。

GPFS 当前 shadow 验证 `gpfs_usage_ratio >= threshold_ratio`，并对低于阈值的对象按“不产生规则匹配”处理，避免把正常对象误报成 mismatch。OOM 当前以旧 `oom_risk_detected` 结果对照四个公共业务条件；六条 PromQL 和 10/40 分钟算法仍只由 Provider 实现。

### State Engine shadow

`<extension_key>.state-shadow` 命名空间保存虚拟状态，不调用 claim、发送器或活动状态写入。每个对象至少比较并保存：`previous_state`、`legacy_next_state`、`shadow_next_state`、`legacy_should_notify`、`shadow_should_notify`、两侧 cooldown 截止时间、去重 key 和 `transition_reason`。

State Shadow 在真实 `NotifyResult` 之前运行，并明确生成两套字段：
`pre_send_state` 是本轮等价比较使用的活动 State 边界，`projected_post_send_state`
是“如果通知成功”的诊断投影。后者不参与本轮 `STATE_TRANSITION_MISMATCH` 或
`COOLDOWN_MISMATCH`。持久化的扁平 `shadow_next_state` 等兼容字段也表示 pre-send
比较值，投影值保存在独立嵌套字段中。真实 Notification outcome 另存于
`extension_notification_outcomes`，因此 Sender/HTTP 失败不会伪装成 Rule mismatch。

OOM 没有显式 Recovery 条件，风险结果为空且整体数据质量为 `ok` 时，State shadow 会扫描之前的 state-shadow 对象并记录 `resolved`；查询失败或 partial/stale/incomplete 时不会把缺失对象猜成恢复。OOM 旧链路的 `firing + claim cooldown` 与公共模型的显式 `cooldown` 在通知决策和截止时间一致时视为等价，但两种具体状态仍保留用于诊断。GPFS 的 rearm、7 天冷却和再次触发按独立稳定身份比较。

### Notification shadow

`<extension_key>.notification-shadow` 只调用现有 Provider formatter 生成计划，不调用 `NotificationSender`，也不解析或替换实际收件人。每个逻辑分组保存并比较 `recipient_set`、`group_key`、`template_key`、`subject`、完整 `included_objects`、`suppressed_objects` 和 `suppression_reason`。OOM 以 `(cluster,user)` 比较完整 Job 对象集合，不能只比较邮件数量。

Notification Shadow 记录的是发送前理论计划，不是实际投递结果。实际 preparation、Sender、
HTTP/provider、delivery、重试和最终 State 更新仍以现有 delivery/state 记录为准；本轮同时
追加独立的 `extension_notification_outcomes` 记录。计划两侧都基于同一份 pre-send State，
不会因为 Shadow 假设成功而提前 suppress，也不会把 legacy 发送失败归类为 Rule mismatch。

所有 shadow 比较共用结构化分类：`RULE_RESULT_MISMATCH`、`OBJECT_SET_MISMATCH`、`STATE_TRANSITION_MISMATCH`、`COOLDOWN_MISMATCH`、`DEDUP_MISMATCH`、`GROUPING_MISMATCH`、`RECIPIENT_MISMATCH`、`DATA_QUALITY_MISMATCH`、`OBSERVATION_TIMESTAMP_MISMATCH`、`EVALUATION_SNAPSHOT_MISMATCH`、`STATE_TIMESTAMP_MISMATCH`、`NOTIFICATION_TIMESTAMP_MISMATCH`、历史兼容的 `TIMESTAMP_MISMATCH`、`TEMPLATE_MISMATCH`、`SUPPRESSION_MISMATCH`。接口和 `extension_shadow_validations` 同时保留完整 `mismatch_counts`，并拆出 `hard_mismatch_counts`（前七类）、`quality_mismatch_counts`（数据质量与语义时间）和 `other_mismatch_counts`（模板/抑制），避免把硬逻辑不等价与运行数据质量问题混为一谈。分类会进入运行日志、任务详情和独立状态记录。数据质量分类比较两侧对象自身的质量状态/代码集合；全局 evaluation quality 只用于运行诊断。不同语义的资源采样时间、状态/事件时间和通知时间只作为 evidence 保存，不直接互相比较。

Shadow 统计同时区分对象集合语义：`candidate_object_count` 是本轮 Observation 发现的候选对象数，`evaluated_object_count` 是对象级数据质量完整、可以参与公共规则评估的数量，`not_evaluable_object_count` 是其余候选对象，`matched_object_count` 是至少命中一条公共 Rule 的去重对象数，`firing_object_count` 是 legacy finding 的去重对象数。历史兼容的 `object_count` 仍表示实际进入两侧比较的对象数，不能单独用来判断本轮是否发现了对象；evaluation-level 的 `partial_data/query_failure` 只用于运行诊断，不替代单对象质量。

shadow 对象状态仍沿用任务 retention 做清理，清理逻辑同样不会删除带活动通知 claim 的状态。历史汇总另存于 `extension_shadow_validations`，并按同一 retention 清理；清理历史汇总不会删除 `extension_states` 中的活动状态。只读 `/api/v1/monitoring/shadow-validation` 接口按 `(extension_key, cluster_id, mismatch_type)` 提供统计和切换 gate，未达到 gate 时不会自动改变活动链路。

## 下一阶段

在 shadow 比较积累足够数据、并完成 OOM 事实/派生指标的等价映射后，按以下顺序继续：

1. 继续积累 OOM、GPFS 的条件、状态和通知 shadow 结果，处理实际数据中的 mismatch；
2. 在确认对象集合、状态迁移、冷却、聚合和收件人保护逻辑等价后，再通过现有运行时完成可回滚切换；
3. 最后再做不要求用户理解 Provider 的公共规则编辑器。

在并行比较和回滚窗口结束前，不删除当前 GPFS/OOM 的活动链路。
