# Job Health Legacy → Extension Platform 接管设计

状态：已实现受控切换基础能力；当前 Job Health 仍保持 `execution_mode=legacy`，本文件不表示已经执行接管。

## 边界

当前 Job Health 仍使用一个 `extension_evaluation` scheduled task 作为唯一执行绑定。Scheduled Task 是触发方式，不是 Extension identity。切换控制记录按 `extension_key=job-health-alert` 保存，暂不引入 Extension Instance 模型。

执行责任分离如下：

| 阶段 | Rule/Provider | State/Cooldown/Dedup | Notification | Sender |
| --- | --- | --- | --- | --- |
| `LEGACY_ACTIVE` | legacy | legacy | legacy | 由原链路决定 |
| `BOOTSTRAP_APPLIED` | legacy | legacy；公共状态只完成 bootstrap | legacy | 由原链路决定 |
| `EXTENSION_STATE_ACTIVE_NOTIFICATION_DRY_RUN` | 公共 Shadow/Rule 与 legacy 只读对比 | Extension active owner | 公共 Runtime dry-run，记录 projected success | 禁止 |
| `EXTENSION_FULL_ACTIVE` | 公共 Shadow/Rule 与 legacy 只读对比 | Extension active owner | 公共 Notification Runtime | 允许，但必须通过切换 Gate |

`ExtensionCutover` 是 durable owner fence。任务执行前会读取它；当 owner 为 Extension 时，legacy 执行会被拒绝。当处于 Stage A 时，active task 只有在 `policy.dry_run=true` 时才能执行，防止配置文件与控制记录短暂不同步时误发通知。

## Legacy → Extension 字段映射

| Legacy | Extension | 迁移方式 |
| --- | --- | --- |
| `AlertRule.key/definition_key` | `ExtensionState.rule_key` | 使用稳定 `definition_key`，否则使用 rule key；只迁移 Job Health 配置声明的规则。 |
| `AlertEvent.cluster_id` / Job identity labels | `ExtensionState.cluster_id/object_key` | 普通 Job 使用 `job_id`；数组 Job 使用 `array_display_id`，内部 `job_id` 只作为证据。 |
| `AlertEvent` + `AlertRuleState.condition_met` | `Data.state` | `firing` 保持 active；非 firing 映射为 `rearmed`/inactive，不产生首次告警。事件与 RuleState 同时存在但语义冲突时阻止 Apply；只有 RuleState 的历史对象也保留其 RuleState 引用。 |
| `AlertRuleState.last_matched_at` | `last_observed_at` + bootstrap evidence | 原始字段保留在 `Data`，不与事件触发时间混用。 |
| `AlertEvent.last_fired_at` | `Data.legacy_last_fired_at` | 仅表示 legacy 事件时间，不当作邮件投递时间。 |
| `AlertEvent.resolved_at` / `AlertRuleState.resolved_at` | `Data.legacy_resolved_at` 与 projected `rearmed` | 保留两种来源；没有可靠身份或来源时阻止 bootstrap。 |
| 成功 `AlertNotificationDelivery.sent_at` | `last_notification_at` | 取同一稳定 legacy fingerprint 的最新成功投递时间。 |
| `AutomationNotificationCooldown.expires_at` | `Data.bootstrap_cooldown_until` | 保存精确剩余边界；同时保存 `cooldown_seconds`。公共 StateStore 在 claim 时优先遵守该边界。 |
| pending `AutomationWorkflowRun` | `next_retry_at` / bootstrap report | 有未完成 retry 时 Bootstrap Apply 阻止，避免把旧重试悄悄丢失或重复触发。 |
| legacy workflow fingerprint | `Data.legacy_dedup_key`、Finding `DedupKey` | 保持 `automation:cooldown:job-health-email:v1:<cluster>:<display_job_id>:<rule>`，禁止 `shadow:` key 进入真实发送。 |
| delivery count | `notification_sequence` | 作为诊断基线保留；不重新从零计数。 |

`AlertEvent.LastFiredAt`、资源 `source_timestamp`、evaluation `evaluated_at` 和 notification `sent_at` 语义不同，bootstrap 不比较它们的数值相等。

## State continuity 与通知来源证据

Bootstrap 保持 Legacy 状态语义和通知来源证据两个独立维度：

| 维度 | 含义 | 运行时影响 |
| --- | --- | --- |
| `ExtensionState.data.state` | `firing`/`active`、`rearmed` 等生命周期状态 | 必须与 Legacy 状态连续；不能因为历史邮件证据不足而改成 suppressed |
| `notification_provenance` | `confirmed_sent`、`confirmed_not_sent` 或 `unknown` | 不改变 Rule/State/Notification plan 的计算；`unknown` 只阻断最终 Full Active gate |
| `notification_evidence` | 成功 delivery、终态失败、未完成 workflow 等证据摘要 | 供审计和切换安全判断；不把 `last_notification_at` 为空直接解释为未发送 |

因此，当前 Legacy firing 对象在 Extension bootstrap 后仍然是 `active`。Legacy `AlertEvent` 是实际通知边界；如果它与滞后的 `AlertRuleState.condition_met` 冲突，映射保持 Event 的生命周期，并把冲突作为 `legacy_state_evidence_conflict` 诊断记录，不把它伪装成 Extension State transition mismatch。如果没有可确认的成功 delivery，Stage A 的 dry-run 仍按相同 State/Cooldown/Dedup 计算 `would_send`；不会为了避免潜在重复而静默 suppress。只有真实的已发送证据才恢复 cooldown，无法确认的 provenance 由 Full Active gate 单独阻断。

上一轮已经完成回滚、且没有 live claim/retry/delivery timestamp 的旧 Bootstrap 行属于 stale baseline。新一轮在 `LEGACY_ACTIVE` 下可以对其重新建立当前 Legacy 快照，保留原 State 行并记录 rebase 来源；同一 cutover 的重复 Apply 仍必须保持幂等，并在 baseline 变化时拒绝覆盖。

## Bootstrap

接口：

```text
GET  /api/v1/system/extensions/job-health-alert/cutover
POST /api/v1/system/extensions/job-health-alert/cutover/bootstrap  {"apply":false}
POST /api/v1/system/extensions/job-health-alert/cutover/bootstrap  {"apply":true}
```

dry-run 只读取 legacy state、成功 delivery、cooldown 和 pending workflow，返回：active/resolved/cooldown、映射数量、identity/state/cooldown/dedup mismatch、unmapped 对象、pending retry 和 duplicate eligibility 风险。

Apply 只写正常 `extension_states`，不改变 task mode、不 claim、不调用 formatter/sender。写入包括 `bootstrap_source`、`bootstrap_version`、`bootstrap_at`、`cutover_id`、legacy references、dedup、通知时间、精确 cooldown 边界和配置中的 cooldown 秒数。相同 baseline 重复 Apply 是幂等的；如果同一 state 的 legacy reference、状态、通知时间、cooldown、dedup 或 sequence 已变化，则拒绝而不是覆盖。

切换前必须没有未完成 legacy retry、无法映射对象、身份冲突、状态冲突或 cooldown/dedup 冲突。Bootstrap dry-run 还会逐个 active object 分类通知 provenance；`unknown` 不改变 Stage A 运行结果，但默认阻断 Full Active。

## Active claim 与阶段切换

切换端点：

```text
POST /api/v1/system/extensions/job-health-alert/cutover/state
POST /api/v1/system/extensions/job-health-alert/cutover/notification
POST /api/v1/system/extensions/job-health-alert/cutover/rollback
```

每一步都要求任务不在运行、没有 scheduler claim、没有 State notification claim、没有 pending retry。State claim 先把 task 设为 `active + dry_run`，再提交 durable Extension owner；发生数据库失败会恢复原 task 配置。Stage A 的 dry-run 走公共 State/Cooldown/Dedup claim 与 projected success，但不调用 Sender、不写外部 delivery、不产生 retry。

Notification Stage B 先检查最近 Shadow health window、Rule/State/Notification plan 等 runtime equivalence blockers，以及独立的 migration safety blockers：active object 的 unknown notification provenance、pending claim/retry、in-flight/unknown delivery result 和当前仍未恢复的 delivery failure。历史 outcome 本身不阻断；同一 idempotency key 后续已有成功 outcome 的旧失败也不阻断；明确 `delivery_status=failed` 且没有未来 retry/in-flight 的记录按 `terminal_failed` 保留审计但不阻断，若之后重新创建 retry，则新 outcome 重新进入阻断判断。然后才切换 `dry_run=false`。若控制记录提交失败，恢复 Stage A 配置。任务执行 fence 在 Stage A 拒绝非 dry-run active，因此不会出现 owner 仍处于 Stage A 但 Sender 已可用的窗口。

只读 Gate 校验允许在 `EXTENSION_STATE_ACTIVE_NOTIFICATION_DRY_RUN` 或已回滚的 `LEGACY_ACTIVE` 下执行；后者复用同一 cutover/generation 已保存的 Stage A 健康证据，不改变 owner、task mode 或通知行为。

Gate 报告明确分为：

```text
runtime_equivalence_blockers
migration_safety_blockers
```

前者表示 Rule/State/Cooldown/Dedup/Notification plan 的真实不等价；后者表示历史证据或外部副作用尚不足以安全接管。两类不能通过修改运行时 `would_send` 结果来混淆。

## 回滚

```text
EXTENSION_FULL_ACTIVE
  → ROLLBACK_RECONCILING
  → 读取 extension_states，更新 legacy AlertEvent/AlertRuleState
  → 以 Extension last_notification_at 重建 legacy cooldown
  → 恢复切换前完整 scheduled-task 配置
  → LEGACY_ACTIVE / owner=legacy
```

Extension state 不删除，回滚后在 `data.cutover_state_frozen=true` 下冻结为审计和再次诊断依据。回滚同时支持可靠的 legacy `AlertEvent` 引用和仅有 `AlertRuleState` 的历史引用；若两者都缺失（包括新对象缺少兼容 evidence），回滚阻止完成，不会猜测或创建 AlertEvent。回滚也不清理 cooldown、retry 或 delivery；任何未完成 claim/retry 先要求 quiesce，避免两个 owner 同时动作。

## 部署机 Job Health Stage A Runbook（人工审核后执行）

本 Runbook 只覆盖部署机的：

    LEGACY_ACTIVE
      → Bootstrap/Rebase
      → Extension State/Cooldown/Dedup owner
      → Notification dry-run Stage A
      → Stage B validate-only

本次禁止进入 Full Active。POST /cutover/notification、dry_run=false 和真实 Sender 均不在本 Runbook 范围内。

### 变更前固定参数

变更单和负责人必须在 Phase 0 开始前确定以下参数；执行人员不得在现场临时选择：

    export CUTOVER_END_STATE="KEEP_STAGE_A"

允许值只有：

    KEEP_STAGE_A
    ROLLBACK_LEGACY

本次建议值为 CUTOVER_END_STATE=KEEP_STAGE_A。该值意味着变更结束时：

    state_owner = extension
    notification_mode = dry_run
    Sender = disabled

这样可以观察真实部署机上的 State/Cooldown/Dedup 演化，但不会向用户发送邮件。dry_run=false、真实 Sender 和 Full Active 必须另立变更单，不属于本 Runbook。

以下示例中的变量由人工根据部署机实际环境填写；示例命令只用于执行 Runbook，不表示本次会自动操作部署机：

    export BASE_URL="https://<deployment-api>"
    export API="$BASE_URL/api/v1"
    export AUTH_HEADER="Authorization: Bearer <deployment-admin-token>"
    export EXTENSION_KEY="job-health-alert"

所有响应、快照和审计 ID 应保存到本次变更目录，例如：

    export CUTOVER_DIR="var/validation/job-health-cutover-$(date -u +%Y%m%dT%H%M%SZ)"
    mkdir -p "$CUTOVER_DIR"

### Phase 0：Preflight

#### 0.1 确认最终状态参数和变更窗口

人工确认变更单已经写明：

    CUTOVER_END_STATE=KEEP_STAGE_A 或 ROLLBACK_LEGACY
    负责人
    cutover 窗口
    回滚负责人

如果参数未确定，STOP，不得进入下一步。

#### 0.2 检查基础服务

    curl -fsS "$BASE_URL/health" | tee "$CUTOVER_DIR/api-health.json"
    pg_isready -d "$OPS_PLATFORM_DATABASE_DSN" | tee "$CUTOVER_DIR/postgres-health.txt"
    REDISCLI_AUTH="$REDIS_PASSWORD" redis-cli -h "$REDIS_HOST" -p "$REDIS_PORT" ping \
      | tee "$CUTOVER_DIR/redis-health.txt"

预期：API、PostgreSQL、Redis 均健康。任一失败，STOP。

#### 0.3 检查当前 owner、phase、任务和通知安全状态

    curl -fsS -H "$AUTH_HEADER" \
      "$API/system/extensions/$EXTENSION_KEY/cutover" \
      | tee "$CUTOVER_DIR/preflight-cutover.json"

    curl -fsS -H "$AUTH_HEADER" \
      "$API/system/tasks" \
      | jq '.items[] | select(.key == "job_health_alert")' \
      | tee "$CUTOVER_DIR/preflight-task.json"

任务列表接口返回全部 Scheduled Task；必须确认筛选结果恰好对应 key 为 job_health_alert、config.extension_key 为 job-health-alert 的唯一任务。

预期：

    phase = LEGACY_ACTIVE
    execution_mode = legacy
    state_owner = legacy
    notification_mode = legacy
    active_claim = 0

首次正式切换时，cutover control 可能尚未创建；这种“未初始化但任务仍为 legacy、没有 owner/claim”的状态等价于 legacy baseline，可以继续进入 Bootstrap dry-run。若 control 已存在，则必须满足上面的 LEGACY_ACTIVE 条件。任务必须处于可安全 quiesce/执行的状态；如果任务正在运行、存在 active claim 或存在未完成切换动作，STOP，不得强切。

#### 0.4 检查 job-health-email

继续检查部署机上的 job-health-email 工作流/通道状态，例如：

    curl -fsS -H "$AUTH_HEADER" \
      "$API/automation/workflows" \
      | jq '.items[] | select(.key == "job-health-email")' \
      | tee "$CUTOVER_DIR/job-health-email.json"

预期必须是暂停/禁用。如果发现 enabled=true：

    STOP

不要由本 Runbook 自动 disable，也不要继续 Bootstrap 或 claim。

> job-health-email 当前禁用属于正式切换前的安全前提；状态不符合预期时必须停止并人工确认，不允许 Runbook 自动修改该状态。

#### 0.5 检查 retry、delivery 和 legacy 状态基线

使用只读 API/SQL 保存以下基线：

    curl -fsS -H "$AUTH_HEADER" \
      "$API/system/extensions/$EXTENSION_KEY/notification-outcomes?status=pending" \
      | tee "$CUTOVER_DIR/notification-safety.json"

该接口的 pending 筛选只返回仍有未来 retry 时间的 outcome；in-flight/unknown delivery 仍以 cutover 状态和下面的只读数据库检查为准。

    curl -fsS -H "$AUTH_HEADER" \
      "$API/system/extensions/$EXTENSION_KEY/cutover" \
      | tee "$CUTOVER_DIR/cutover-state.json"

只读检查 Extension State 的 claim/retry 字段时使用部署机 PostgreSQL 的只读连接；当前没有公开的 /extensions/:key/states API：

    psql "$OPS_PLATFORM_DATABASE_DSN" -v ON_ERROR_STOP=1 -c \
      "SELECT extension_key, count(*) AS state_count,
              count(*) FILTER (WHERE pending_claim_id <> '') AS active_claim_count,
              count(*) FILTER (WHERE next_retry_at IS NOT NULL AND next_retry_at > NOW()) AS retry_count
         FROM extension_states
        WHERE extension_key = 'job-health-alert'
        GROUP BY extension_key;" \
      | tee "$CUTOVER_DIR/extension-state-safety.txt"

预期：

    pending retry = 0
    in-flight = 0
    unknown delivery = 0

如果存在 pending retry、in-flight 或 unknown delivery，STOP；不得通过删除 outcome、重置 cooldown 或人工标记成功来清除阻断。

### Phase 1：Bootstrap / Rebase dry-run

先判断部署机是否存在上一轮 rehearsal 留下的 frozen Extension State。该判断只能读取 cutover/state 元数据和数据库状态，不能删除、覆盖或原地改写 frozen generation。

#### 1.1 存在 frozen Extension State 时的固定顺序

必须严格按以下顺序执行，任何一步都要人工检查结果后才能继续：

    Rebase dry-run
    → 人工检查结果
    → Rebase apply
    → Bootstrap dry-run
    → 人工检查结果
    → Bootstrap apply

执行 Rebase dry-run：

    curl -fsS -X POST \
      -H "$AUTH_HEADER" -H 'Content-Type: application/json' \
      "$API/system/extensions/$EXTENSION_KEY/cutover/rebase" \
      -d '{"apply":false}' \
      | tee "$CUTOVER_DIR/rebase-dry-run.json"

人工检查至少包括：

    projected_generation
    old generation 是否保持 frozen/只读
    changed / new / removed objects
    active / resolved / cooldown 数量
    cooldown deadline 是否保留
    dedup/fingerprint 是否保留
    identity conflicts
    baseline conflicts

如果存在无法解释的 conflict、identity mismatch、cooldown 改变、dedup 改变、pending retry 或未知 delivery，STOP。

只有人工确认 Rebase dry-run 结果后，才允许执行 Rebase apply：

    curl -fsS -X POST \
      -H "$AUTH_HEADER" -H 'Content-Type: application/json' \
      "$API/system/extensions/$EXTENSION_KEY/cutover/rebase" \
      -d '{"apply":true}' \
      | tee "$CUTOVER_DIR/rebase-apply.json"

Rebase apply 成功后，必须检查新 generation 已创建、旧 generation 未修改，并保存返回的 generation/hash。然后才执行 Bootstrap dry-run：

    curl -fsS -X POST \
      -H "$AUTH_HEADER" -H 'Content-Type: application/json' \
      "$API/system/extensions/$EXTENSION_KEY/cutover/bootstrap" \
      -d '{"apply":false}' \
      | tee "$CUTOVER_DIR/bootstrap-dry-run.json"

人工检查 Bootstrap dry-run 通过后，才允许 Bootstrap apply：

    curl -fsS -X POST \
      -H "$AUTH_HEADER" -H 'Content-Type: application/json' \
      "$API/system/extensions/$EXTENSION_KEY/cutover/bootstrap" \
      -d '{"apply":true}' \
      | tee "$CUTOVER_DIR/bootstrap-apply.json"

禁止使用以下缩短顺序：

    Rebase dry-run → 直接 Bootstrap apply

#### 1.2 不存在 frozen Extension State 时的固定顺序

只能执行：

    Bootstrap dry-run
    → 人工检查结果
    → Bootstrap apply

    curl -fsS -X POST \
      -H "$AUTH_HEADER" -H 'Content-Type: application/json' \
      "$API/system/extensions/$EXTENSION_KEY/cutover/bootstrap" \
      -d '{"apply":false}' \
      | tee "$CUTOVER_DIR/bootstrap-dry-run.json"

人工检查通过后：

    curl -fsS -X POST \
      -H "$AUTH_HEADER" -H 'Content-Type: application/json' \
      "$API/system/extensions/$EXTENSION_KEY/cutover/bootstrap" \
      -d '{"apply":true}' \
      | tee "$CUTOVER_DIR/bootstrap-apply.json"

每一步都必须先检查返回结果和审计事件，再进入下一步。

#### 1.3 Bootstrap dry-run 的统一通过条件

无论是否经过 Rebase，Bootstrap dry-run 至少必须确认：

    unmapped = 0
    identity_mismatch = 0
    state_mismatch = 0
    cooldown_mismatch = 0
    dedup_mismatch = 0
    unexpected_notification_eligible = 0
    pending_retry = 0
    in_flight = 0
    unknown_delivery = 0

当前 legacy firing 对象必须映射为 Extension active，不能因通知 provenance 不确定而改变 State。confirmed_sent 的 last notification/cooldown 必须保留；confirmed_not_sent 和 unknown 由 Gate 作为迁移安全信息处理，不得通过运行时安全 suppression 伪造等价结果。

Bootstrap apply 后必须立即重复执行一次相同 apply 或等价幂等校验：

    不新增重复 State
    不改变 cooldown deadline
    不改变 last_notification_at
    不改变 notification sequence
    不改变 dedup fingerprint

任一项不满足，STOP。

### Phase 2：Bootstrap 后切换前检查

在 claim State owner 前再次运行 Bootstrap dry-run/projected report。此时仍不得让 Extension 接管真实 State，也不得调用 Sender。

    curl -fsS -X POST \
      -H "$AUTH_HEADER" -H 'Content-Type: application/json' \
      "$API/system/extensions/$EXTENSION_KEY/cutover/bootstrap" \
      -d '{"apply":false}' \
      | tee "$CUTOVER_DIR/projected-before-claim.json"

使用该只读 report 检查：

    already_active_count
    unexpected_new_firing_count = 0
    would_send_count
    unexpected_would_send_count = 0

如果 would_send=true，必须能由 legacy 当前时间线、cooldown、dedup 和 notification provenance 解释；无法解释时，STOP。

### Phase 3：State Claim，进入 Stage A

仅在 Phase 0–2 全部通过后执行：

    curl -fsS -X POST \
      -H "$AUTH_HEADER" -H 'Content-Type: application/json' \
      "$API/system/extensions/$EXTENSION_KEY/cutover/state" \
      -d '{}' \
      | tee "$CUTOVER_DIR/state-claim.json"

预期状态：

    phase = EXTENSION_STATE_ACTIVE_NOTIFICATION_DRY_RUN
    state_owner = extension
    notification_mode = dry_run
    Sender = forbidden

该 State claim 响应不直接返回完整 Scheduled Task 配置；必须再次读取 /api/v1/system/tasks 并筛选 job_health_alert，确认其 config.execution_mode=active、config.policy.dry_run=true、config.cutover_phase=EXTENSION_STATE_ACTIVE_NOTIFICATION_DRY_RUN。

同时确认 legacy owner fence：

    legacy evaluator no-op/rejected: active owner = extension
    legacy AlertEvent/AlertRuleState 不再 mutation
    legacy task cursor 不推进

如果任务正在运行、存在 active claim 或检测到 owner race，不得强切；等待安全边界或执行预先批准的 rollback。

### Phase 4：Stage A 观察

Stage A 必须满足代码 Gate 要求的连续健康周期数。当前要求是：

    每个 cluster 连续 5 个健康 evaluation cycle

人工不得减少 Gate 要求的周期数，也不需要额外增加无意义周期。每轮记录：

    evaluation_id
    evaluated_at
    cluster
    candidate_object_count
    evaluated_object_count
    not_evaluable_object_count
    new_firing
    continued_active
    resolved
    suppressed
    rule_mismatch
    state_mismatch
    cooldown_mismatch
    dedup_mismatch
    notification_mismatch
    shadow_error
    query_failure
    cluster_fatal
    sender_called
    retry_created
    owner_conflict
    would_send

一个健康周期必须同时满足：

    rule mismatch = 0
    state mismatch = 0
    cooldown mismatch = 0
    dedup mismatch = 0
    notification mismatch = 0
    shadow error = 0
    query failure = 0
    cluster fatal = 0
    sender_called = 0
    retry_created = 0
    owner_conflict = 0

如果中途出现一个失败周期：

    连续健康周期计数重新开始

不能使用“5 个周期中 4 个成功”通过 Gate。一次性达到代码要求的 5 个连续周期后停止额外等待，不人为延长观察。

对象级数据质量继续按以下语义处理：

    object-level partial
      → 只影响当前 Job
      → not_evaluable
      → 不推进 State
      → 不 recovery
      → 不 notification

对象级 partial 不自动阻断同一 cluster 的其他完整对象；只有 cluster fatal 或 query failure 等 cluster-level 问题阻断整个 cluster。

### Phase 5：Stage B validate-only

每个 cluster 满足连续 5 个健康周期后，只执行现有只读接口：

    GET /api/v1/system/extensions/job-health-alert/cutover/notification/validate

    curl -fsS -H "$AUTH_HEADER" \
      "$API/system/extensions/$EXTENSION_KEY/cutover/notification/validate" \
      | tee "$CUTOVER_DIR/stage-b-validate-only.json"

预期：

    eligible = true
    would_change = false
    runtime_equivalence_blockers = 0
    migration_safety_blockers = 0
    pending_retry = 0
    in_flight = 0
    unknown_delivery = 0

Stage B validate-only 通过也不代表可以启用真实通知。禁止调用：

    POST /cutover/notification
    dry_run=false

### Phase 6：按变更前确定的 CUTOVER_END_STATE 收尾

Phase 6 不允许现场临时选择，严格执行 Phase 0 已确认的 CUTOVER_END_STATE。

#### 6.1 CUTOVER_END_STATE=KEEP_STAGE_A

保留：

    phase = EXTENSION_STATE_ACTIVE_NOTIFICATION_DRY_RUN
    state_owner = extension
    notification_mode = dry_run
    Sender = disabled

此状态用于继续观察真实 State/Cooldown/Dedup 演化。Full Active（dry_run=false、真实 Sender）必须另立变更单、重新执行 Gate，不属于本 Runbook。

#### 6.2 CUTOVER_END_STATE=ROLLBACK_LEGACY

按既有 rollback/reconciliation API 执行：

    curl -fsS -X POST \
      -H "$AUTH_HEADER" -H 'Content-Type: application/json' \
      "$API/system/extensions/$EXTENSION_KEY/cutover/rollback" \
      -d '{}' \
      | tee "$CUTOVER_DIR/rollback.json"

预期：

    phase = LEGACY_ACTIVE
    execution_mode = legacy
    state_owner = legacy
    notification_mode = legacy
    active_claim = 0
    pending_retry = 0
    Sender called = 0

Extension State、generation、cutover events 和 Notification Outcome 只冻结保留，不删除、不清理。Rollback 完成后运行一个正常 Legacy evaluation，确认 State、Cooldown、Dedup 连续，且没有意外 notification eligibility。

### STOP / ROLLBACK 条件

出现以下任一情况，立即停止推进；若 CUTOVER_END_STATE 已预先确定为 ROLLBACK_LEGACY，在任务安全 quiesce 后执行 rollback：

    state mismatch > 0
    cooldown mismatch > 0
    dedup mismatch > 0
    notification mismatch > 0
    shadow/runtime error
    cluster fatal
    query failure
    owner conflict
    Sender called > 0
    retry_created > 0
    legacy owner fence 失效
    unexpected new firing 无法由 Legacy 时间线解释
    unexpected notification eligibility 无法解释

停止后不得通过删除 State、清理 Notification Outcome、重置 cooldown、人工标记发送成功或修改 Legacy 数据来恢复通过。若变更单选择 KEEP_STAGE_A，应保持 Sender 禁止并由负责人另行确认 rollback；不得在现场临时把结束状态改成另一方案。

### 最终检查清单

执行人员在关闭变更前逐项记录：

    [ ] CUTOVER_END_STATE 在变更开始前已由变更单/负责人确定
    [ ] API/PostgreSQL/Redis 健康
    [ ] job-health-email 在全程保持暂停/禁用；Runbook 未自动修改
    [ ] pending retry = 0
    [ ] in-flight = 0
    [ ] unknown delivery = 0
    [ ] frozen generation 若存在，已严格执行 Rebase dry-run → 人工检查 → Rebase apply → Bootstrap dry-run → Bootstrap apply
    [ ] 无 frozen generation 时已执行 Bootstrap dry-run → 人工检查 → Bootstrap apply
    [ ] Bootstrap 映射、State、Cooldown、Dedup 和幂等检查通过
    [ ] owner 唯一，legacy owner fence 生效
    [ ] 每个 cluster 连续 5 个健康 evaluation cycle，且失败后计数会重新开始
    [ ] object-level partial 只影响当前 Job，不推进其 State/recovery/notification
    [ ] 无 cluster fatal/query failure
    [ ] sender_called = 0
    [ ] retry_created = 0
    [ ] Stage B 仅 validate-only，未调用 notification 切换接口
    [ ] 未设置 dry_run=false
    [ ] 未启用真实 Sender
    [ ] 未删除 Legacy 数据、Extension State 或 Notification Outcome
    [ ] 已按 CUTOVER_END_STATE 收尾并保存审计事件、快照和日志

本 Runbook 不执行 Legacy retirement；AlertRule、AlertEvent、legacy formatter、旧配置和历史数据必须保留完整回滚窗口。
