# 平台全量审查记录

> 文档状态：历史归档。仅用于追溯 2026 年 6 月的问题背景，不代表当前实现或规划。

这份文档记录我对当前平台代码的整体审查结论。重点不是性能或安全细节，而是平台的核心语义是否和“配置驱动、前端创建、配置文件为源头、数据库只承载运行态”这条方向一致。

当前结论很直接：

- 平台已经有了很多“配置化”的表象，但不少业务定义仍然直接落在数据库和启动代码里。
- 前端虽然能编辑配置，但很多地方还在把“运行态、业务定义、默认值、兼容迁移”混在一起。
- 这会让平台看起来像一套可管理系统，但实际上很多定义仍是内置的、半硬编码的。

## 当前设计要求和新暴露问题

这部分是后续改造的硬约束，优先级高于兼容旧页面、旧数据和旧预览。

## 2026-06-08 配置驱动边界修正

平台目标不是把所有业务对象都做成 JSON 解释器。可以稳定抽象的领域模型应保留在代码里；会随集群、exporter、节点类型、文件系统或部署环境变化的部分必须配置化。

可以偏固定的领域对象：

- Slurm 作业对象：作业 ID、用户、作业名、分区、状态、原因、提交/开始/结束时间、运行节点、资源申请量、资源使用量、健康状态、事件流水、历史终态。
- 作业历史模型：当前归档、历史终态、资源趋势、节点级资源样本、GPU 明细。
- 平台权限、审计、消息、任务调度等通用机制模型。

必须配置化的变化点：

- Prometheus 指标名、PromQL、label 映射、rate window、采样步长、缓存和保留策略。
- 不同节点类型、不同 exporter、不同集群展示哪些指标、以什么顺序和格式展示。
- 存储系统类型、容量/配额/物理盘/文件系统指标映射。
- 告警阈值、持续时间、通知策略、通知模板。
- 分析页面的数据集、指标变量、聚合维度、时间窗口、图表类型。

当前实现调整：

- 作业历史补采仍写入固定的 `JobHistorySample` / `JobNodeHistorySample` 模型。
- 补采使用的 Slurm exporter 指标已经显式放入 `configs/scheduled-tasks/job_history_backfill.json` 的 `backfill.job_metrics` 和 `backfill.node_metrics`。
- 后端保留 Slurm 默认指标作为兜底机制，但正常配置包应显式声明指标适配，避免指标语义隐藏在 Go 代码里。

## 2026-05-31 作业监控配置驱动重构方向

本轮确认 `job_monitoring` 当前还没有真正配置驱动。平台参数已经从配置文件投影，但作业监控运行链路仍有大量隐式规则在后端代码里。

以 `job.id` 为例，当前真实运行时不是由 `job.id.config.generated_by.input_selector` 生成身份，而是由每个 `job.query.*` 查询变量自己的 `config.identity.labels` 提取作业 ID：

- 模板 `configs/metric-templates/job-monitoring-default.json` 的 `job_monitoring.queries` 声明执行哪些 `job.query.*`。
- 每个 `job.query.*` 的 `identity.target_variable=job.id` 和 `identity.labels` 声明从 Prometheus labels 取哪个作业 ID。
- 后端把 query 的 `kind` 映射到 identity，再在 `jobMonitoringSampleIdentity` 中提取 job id。
- 后端以 `groups[jobID]` 聚合样本，并直接写入 `variableValues["job.id"] = jobID`。
- `job.id.generated_by.input_selector` 目前主要用于诊断和血缘解释，不是运行时主规则；这会误导配置用户。

这说明当前模型的问题不是“前端看不到生命周期”，而是“生命周期编排规则本身没有配置化”。后续不保留旧数据兼容，旧逻辑和新模型冲突时直接替换。

### 必须推掉的旧隐式入口

- `job_monitoring.queries` 只是一组变量引用，不能表达为什么执行、是否必需、执行顺序、失败策略、身份变量和合并策略。
- `job.id.generated_by.input_selector` 是误导性配置，运行时不按它生成 `job.id`。
- `kind -> identity`、`kind -> aggregation_rule` 的关联主要由后端代码理解，用户无法从模板里完整看懂执行链路。
- `defaultJobMonitoringQueries`、`defaultJobMonitoringAggregationRules`、`defaultJobMonitoringFieldDefinitions`、`defaultJobMonitoringTopConfigs`、`defaultJobMonitoringSummaryConfigs` 自动扫描平台变量生成运行配置，这种“扫库补运行计划”的方式要逐步删除。
- action 操作如 `set_field`、`set_from_label`、`collect_from_label`、`touch` 等可以作为可配置执行原语保留，但 action 与输入变量、目标变量、目标字段的关系必须在模板执行计划里显式声明。

### 新目标模型

作业监控模板必须显式声明执行计划，而不是依赖后端扫变量和隐式推断：

```json
{
  "job_monitoring": {
    "execution_plan": {
      "subject_type": "job",
      "identity_variable": "job.id",
      "merge": {
        "strategy": "merge_by_identity"
      },
      "queries": [
        {
          "variable_key": "job.query.cluster_info",
          "required": true,
          "order": 100
        }
      ]
    },
    "identity_rules": [
      {
        "target_variable": "job.id",
        "target_field": "job_id",
        "inputs": [
          {
            "variable_key": "job.query.cluster_info",
            "value_from": "labels",
            "label_candidates": ["$job_id_label", "job_id", "jobid"]
          }
        ]
      }
    ],
    "aggregation_rules": [
      {
        "input_variable": "job.query.cluster_info",
        "actions": [
          {
            "op": "set_from_label",
            "target_variable": "job.user",
            "target_field": "user",
            "label": "user"
          }
        ]
      }
    ]
  }
}
```

### 改造顺序

1. 先把 `job-monitoring-default.json` 改成 `execution_plan`、`identity_rules`、显式 `aggregation_rules`。
2. 删除 `job.id.generated_by.input_selector` 这类运行时不生效的旧配置。
3. 后端 `parseJobMetricConfig` 只读取新结构，不 fallback 旧 `queries`。
4. 后端运行时按 `execution_plan.queries` 执行，按 `identity_rules` 提取身份，按显式 `aggregation_rules` 写字段。
5. 诊断接口检查新配置闭环：query 是否存在、identity 输入是否存在、label 候选是否声明、action 目标变量是否存在。
6. 前端后续围绕新模型做结构化编辑，不再包装旧隐式逻辑。

## 2026-05-28 最新处理进度

本轮继续把“业务定义在数据库里”的模块拆成“配置文件为源头，数据库只做投影/运行态”。

已完成：

- 数据源定义已切到 `configs/datasources/`。前端创建/编辑/删除数据源会写配置文件；运行链路只读取 `definition_source=config_file` 的数据库投影。
- 监控模板定义已切到 `configs/metric-templates/`。模板列表、诊断和渲染前会同步配置文件；旧数据库裸模板不再参与运行。
- 监控模板绑定定义已切到 `configs/metric-template-bindings/`。监控页面、节点表格、作业监控现在要求模板和绑定都来自配置文件投影，历史数据库绑定不会继续生效。
- 告警规则定义已切到 `configs/alert-rules/`。告警规则 CRUD 会写配置文件；告警状态和事件继续保存在数据库。
- 平台参数定义已切到 `configs/platform-variables/variable-patches.json`。后端启动后的查询、预览、采样、作业监控 selector、数据源发现规则都先同步配置文件投影，并只使用 `definition_source=config_file` 的平台参数。
- 数据库模型新增 `definition_source` / `definition_key`，用于明确“这是配置文件投影”，避免旧库记录继续被当成业务定义。
- 平台参数采样结果、告警状态、告警事件、调度任务状态仍保存在数据库，属于运行态。
- 配置引用已经从数据库 ID 收口到稳定 key/code/hostname：数据源保存使用 `cluster_codes`，模板绑定保存使用 `template_key` / `cluster_code` / `node_hostname`，告警规则保存使用 `data_source_key` / `variable_key` / `cluster_code` / `node_hostname`，平台参数保存使用 `data_source_key` / `metric_template_key`。
- 前端的数据源、监控模板绑定、节点健康绑定、作业监控绑定、告警规则、平台参数编辑入口已经改为提交稳定标识，不再提交旧的业务定义 ID。
- 配置文件写回不再输出 `cluster_ids`、`template_id`、`data_source_id`、`variable_id`、`metric_template_id`、`node_id` 这类定义引用字段；DB ID 只作为投影后的内部关联和运行态响应存在。
- 调度任务配置也已从 `data_source_ids` / `cluster_ids` / `variable_ids` 改为 `data_source_keys` / `cluster_codes` / `variable_keys`。调度任务页面和后端执行链路都会按稳定标识保存和筛选，运行时再解析为内部投影 ID。
- 告警规则评估已接入配置驱动调度任务 `alert_rule_evaluation`，由 `configs/scheduled-tasks/alert_rule_evaluation.json` 控制评估周期、数据源范围、集群范围、规则范围、变量范围以及是否评估 PromQL/变量告警。PromQL 告警和变量告警都会通过 `alert_rule_states` 判断 `for_seconds`，告警事件继续写入 `alert_events`。
- `configs/datasources/`、`configs/metric-template-bindings/`、`configs/alert-rules/` 的说明文档已去掉“兼容旧 ID”的表述。
- 平台参数配置里的锁字段已把 `data_source_id` / `metric_template_id` 改成 `data_source_key` / `metric_template_key`；`cluster_id` / `node_id` 这类仍出现在样本主键和运行态结果字段里的内容暂时保留，因为它们不是业务定义引用。
- 启动后发现旧 `metric_profiles` 外键会阻止过期数据源投影删除，已在数据源投影清理时同步删除旧 profile 依赖，避免旧业务表继续卡住配置投影。
- 启动后还发现过期平台参数投影会被历史样本、告警规则和告警状态外键阻止删除，已在平台参数投影清理时同步清掉这些运行态/旧规则依赖。随后平台参数列表接口已验证返回 200。
- `configs/` 下已经没有 `data_source_ids` / `cluster_ids` / `variable_ids` / `template_id` / `data_source_id` / `variable_id` / `metric_template_id` 这类 JSON 定义字段。

已验证：

- `cd backend && GOCACHE=/tmp/go-build go test ./...` 通过。
- `cd frontend && pnpm build` 通过。
- 后端已启动在 `http://127.0.0.1:18080`，`/health` 返回 `status=ok`。
- 前端已启动在 `http://127.0.0.1:5173`，代理目标为 `http://127.0.0.1:18080`。
- 已用管理员 token 验证 `GET /api/v1/platform-variables?page=1&page_size=1` 返回 200。

当前重要边界：

- 旧数据库里没有配置文件来源的 `DataSource`、`MetricTemplate`、`MetricTemplateBinding`、`AlertRule`、`PlatformVariable` 不再参与运行。
- 当前没有自动把旧数据库业务定义导出成配置包；如果需要保留旧环境内容，应通过配置文件显式导入或前端重新保存。
- 平台参数写回目前统一落到 `configs/platform-variables/variable-patches.json`，避免同一个 key 同时存在于多个 JSON 文件造成冲突。
- 旧 ID 输入兼容已经从主要保存入口移除。后续如果发现导入包或边缘工具仍要求 ID，应直接改成 key/code/hostname，不需要保留旧逻辑。

说明：下面较早章节保留了历史审查记录，部分“仍是数据库定义模型”的表述已被本节最新进展覆盖。后续继续处理时，以本节状态为准。

### 设计要求

- 平台必须是“配置文件驱动”的框架，不是启动后自带业务内容的平台。
- 如果没有接入 Prometheus 数据源，也没有显式导入配置包，平台只能保留登录、权限、基础配置、导入导出等框架能力，不应出现作业、节点、GPU、告警、采样等业务参数或任务。
- 所有业务定义都应来自配置文件或用户通过前端写入的配置文件。
- 前端操作的是配置定义，不是直接把业务定义塞进数据库。
- 后端启动后只加载配置文件到内存执行，不应在启动代码里硬编码生成业务定义。
- 数据库只保存运行态、历史、审计、缓存、执行结果和必要的基础账号/角色初始化状态。
- 调度任务、平台参数、数据源发现、监控模板、告警规则都应遵循同一原则：定义在配置文件，执行状态在数据库。
- 配置导入导出是面向所有用户的通用能力，不应为了一次迁移增加临时接口、dry-run 接口或只适合当前环境的硬编码逻辑。
- 旧代码、旧页面、旧数据不需要兼容；如果旧逻辑和新设计冲突，应直接删除或替换。

### 当前暴露的问题

- `DataSource`、`MetricTemplate`、`AlertRule`、`PlatformVariable` 仍然主要是数据库定义模型，和“配置文件为源头”的目标不一致。
- 平台参数虽然已经去掉大量 `usage` 推断，但数据源、监控模板、告警规则仍没有完成“配置定义 / 运行态”拆分。
- 数据源发现目前依赖平台参数配置和 Prometheus 数据源；如果配置或数据源缺失，应明确显示“无法执行/配置不完整”，不能静默生成默认发现逻辑。
- 平台参数采样任务启动后出现过 `sampled variables=0, samples=0, skipped=0, errors=6`，说明当前运行态已经能暴露执行失败，但页面和配置校验还需要进一步解释失败来自哪些参数、哪个数据源、哪段配置。
- 采样任务本身可以存在，但必须由配置文件定义，并且配置里要明确数据源、调度策略、采样哪些参数、结果写到哪里；不能靠页面或后端默认任务隐式生成。
- 如果没有数据源，平台参数采样、数据源发现、监控查询、作业监控这类能力都应该表现为“未配置/不可执行”，而不是出现默认数据或默认字段。
- 后续重点不再是修某个展示 bug，而是继续把“业务定义在数据库里”这类模型拆掉。

## 1. 根问题：业务定义和运行态没有彻底分离

当前平台里，`DataSource`、`MetricTemplate`、`AlertRule`、`PlatformVariable` 仍是数据库模型，且运行时直接 CRUD 这些记录。调度任务定义已经从数据库模型里拆出，当前只保留运行态表。

证据：

- [backend/internal/models/datasource.go](/root/ops-platform/backend/internal/models/datasource.go:5)
- [backend/internal/database/database.go](/root/ops-platform/backend/internal/database/database.go:22)

问题不在“有没有数据库”，而在于数据库现在同时承担了两种职责：

1. 业务定义本体。
2. 运行状态和执行结果。

这会直接导致以下后果：

- 配置文件和数据库容易不一致。
- 启动时、刷新时、页面编辑时到底谁是源头不清楚。
- 业务定义一旦写进数据库，就容易被误当成平台默认内容。

如果按你要求的模型，应该是：

- 配置文件是定义源。
- 前端编辑的是配置文件内容。
- 后端加载配置到内存执行。
- 数据库只保存运行态、历史、审计、缓存和状态。

## 2. 调度任务已经切到配置文件中心

调度任务已经从“数据库中心”切到“配置文件中心”。

证据：

- [backend/internal/models/datasource.go](/root/ops-platform/backend/internal/models/datasource.go:32)
- [backend/internal/jobs/scheduler.go](/root/ops-platform/backend/internal/jobs/scheduler.go:79)

当前状态是：

- 任务定义已经能写到 `configs/scheduled-tasks/` 目录下的独立 JSON 文件，这一步对了。
- 定时执行和手动运行已经改成从配置文件生成任务视图，再叠加数据库运行态。
- 运行态已经拆到 `scheduled_task_states`。
- 后端代码里的调度任务定义类型已经从 `models.ScheduledTask` 数据库模型改成 `ScheduledTaskView` 执行视图。
- 平台参数引用索引已经不再查询旧 `scheduled_tasks` 表，避免旧表继续参与业务判断。

当前实现是：

> UI 创建/编辑/导入 -> 写独立配置文件 -> 运行时按配置文件生成执行视图 -> 叠加 `scheduled_task_states` 运行态 -> 执行

### 这块为什么必须改

因为调度任务不是一次性记录，而是平台行为定义。  
如果它落在数据库里，就会天然变成“平台默认数据”，而不是“用户显式配置”。

### 当前剩余边界

调度任务主链路暂时不再作为当前待办。后续如果扩展任务模板、引用索引或状态统计，仍必须从 `configs/scheduled-tasks/` 读取定义，从 `scheduled_task_states` 读取运行态。

## 3. 平台启动仍然会写入默认业务数据

这部分默认角色和默认管理员用户已经回到“初始化导入”路径，而不是运行时默认行为。

证据：

- [backend/internal/database/database.go](/root/ops-platform/backend/internal/database/database.go:47)
- [backend/internal/database/database.go](/root/ops-platform/backend/internal/database/database.go:120)
- [backend/internal/database/database.go](/root/ops-platform/backend/internal/database/database.go:151)

这里原来的风险是：

- 平台启动后并不是“只有框架”，而是自动长出一批默认业务实体。
- 如果目标是“没有数据源就没有业务内容”，这种 boot seeding 仍然是例外数据。
- 这些默认用户和角色会掩盖真正的配置缺失问题。

### 我的判断

这类种植应该被严格限定为安装初始化，而不是平台运行时默认行为。  
如果保留，也应该明确标记成“安装向导/初始化包”，不能让它混成业务内容。

现在这部分仍然会在初始化阶段自动导入，但它应被视为安装/初始化配置，而不是平台业务默认数据。
初始化导入的 `admin` 账号已经补上首次强制改密标记，避免初始化密码长期可用。

## 4. 已处理项

已完成并移出当前待办：

- 登录链路现在直接展示后端真实错误，401 只用于已登录态接口。
- 前端代理默认目标已改成 `http://127.0.0.1:18080`，不再默认命中旧端口。
- 旧的默认调度任务包已经删掉，不再由代码默认生成。
- 三条调度任务已经回到 `configs/scheduled-tasks/` 下的独立配置文件里，作为配置文件加载项存在。
- 三条调度任务配置文件里的运行态 `status` 字段已经移除，配置文件只保留任务定义。
- 调度任务后端不再用 `normalizeTaskConfig` 静默补齐 `source / query / transform / sink / policy` 业务配置；缺少关键配置会直接报错。
- Prometheus 状态同步任务已经把实际查询模板写入配置文件，不再依赖后端按数据源配置或平台参数隐式拼查询。
- 调度任务运行态已经从任务定义里拆出，后端新增 `scheduled_task_states` 只保存状态、最近执行时间、执行结果和次数；配置定义不再写回旧的 `scheduled_tasks` 主数据表。
- 后端已删除 `models.ScheduledTask` 数据库模型形态，调度任务列表使用 `ScheduledTaskView` 这种执行视图结构返回。
- 平台参数引用索引已经停止查询旧 `scheduled_tasks` 表，避免旧表成为隐藏定义源。
- 调度任务前端列表已经拆成“配置定义”和“运行状态”两个视图，用户能明确区分会写入配置文件的字段和只来自运行态的执行结果。
- 状态同步任务新建表单已经要求显式填写 PromQL 模板，不再让用户创建一个看起来完整但实际依赖后端隐式查询逻辑的任务。
- 后端启动时会清理历史遗留的旧 `scheduled_tasks` 表，避免历史数据库里残留一份已经不再使用的任务定义源。
- 当前数据库已验证：旧 `scheduled_tasks` 表不存在，`scheduled_task_states` 运行态表存在。
- 平台参数引用索引已经重新接回调度任务引用，但读取源是 `configs/scheduled-tasks/` 下的配置文件，而不是旧 `scheduled_tasks` 表。
- 平台参数保存链路已经要求显式 schema：`parameter_kind`、`parameter_role`、`source_kind`、`subject_type`、`availability` 缺失或非法时后端拒绝保存。
- 平台参数前端新增了参数类型、参数角色、调用范围、可调用上下文和可见性表单项，不再只能靠高级 JSON 手写这些核心语义。
- 初始化导入的 `admin` 账号现在会带 `must_change_password` 标记，首次登录后必须先改密。
- 数据库初始化层中未被调用的监控模板业务迁移代码已经删除，不再保留按 `job_table`、`job_query`、`job_aggregation` 推断模板配置的旧入口。

## 5. 调度任务主链路已收敛

调度任务主链路已经改成：

> UI 创建/编辑/导入 -> 写 `configs/scheduled-tasks/` 独立 JSON -> 后端加载配置文件生成执行视图 -> `scheduled_task_states` 只记录运行态

后续如果继续扩展任务引用、任务模板、任务状态统计，也要坚持从配置文件读取定义，从运行态表读取结果。

## 6. 调度任务页面已经基本切到“配置文件编辑器”

前端已经把调度任务改成了分段表单，并把列表拆成“配置定义”和“运行状态”两个视图。

证据：

- [frontend/src/views/ScheduledTasks.vue](/root/ops-platform/frontend/src/views/ScheduledTasks.vue:1)
- [backend/internal/jobs/scheduler.go](/root/ops-platform/backend/internal/jobs/scheduler.go:79)

当前状态：

- 页面上的“新建配置”会写入配置文件，执行入口也会读取配置文件视图。
- “导入/导出”已经改成配置包。
- “配置定义”视图展示 key、类型、范围、启用、周期、配置摘要。
- “运行状态”视图展示状态、最近执行时间、耗时、次数和结果。

### 更关键的一点

目前页面能表达 `source / query / transform / sink / policy`，后端也开始要求这些配置显式存在。运行态已经切到 `scheduled_task_states`，前端也已经把定义和状态分开展示。

这块不再作为当前待办继续推进；同样的“定义/运行态拆分”要推广到平台参数、监控模板、告警规则等模块。

## 7. 平台参数页仍然有大量“语义+展示+引用”混合问题

平台参数已经比最初收敛了很多。当前已经把列表和预览的返回层补成了统一 schema，但前端编辑器和一些旧 fallback 还没有完全收干净。

证据：

- [历史平台变量说明](../2026-07/HISTORICAL-platform-variables-2026-07.md)
- [现行平台参数说明](../../architecture/platform-parameters.md)
- [frontend/src/views/PlatformVariables.vue](/root/ops-platform/frontend/src/views/PlatformVariables.vue:1)
- [backend/internal/api/platform_variables.go](/root/ops-platform/backend/internal/api/platform_variables.go:2261)

当前仍然能看到的问题类型：

- 前端编辑器仍有少量旧字段展示和局部配置推断，但主要来源、运行类型、参数类型和调用范围已经切到 schema 字段。
- 后端还有大量 `config["xxx"]` 级别的容错读取，但保存入口已经开始把核心 schema 变成强约束。
- 一些 legacy / fallback 字段仍然存在于配置和逻辑里。

### 这意味着什么

平台参数虽然已经在向“语义资产”走，但还没有完全做到：

- schema 驱动
- 可校验
- 可导入导出
- 可解释来源
- 可明确调用范围

### 建议方向

- 参数定义要有显式 schema。
- 前端按 schema 渲染，而不是自己推断。
- 后端要把“合法配置”和“运行可执行配置”分开校验。

### 当前进度

- 列表和预览不再自动补齐 `parameter_kind`、`parameter_role` 和 `availability`，返回的是原始配置。
- 新建参数表单已经不再自动塞 `job / job_table / health` 这类业务默认值，用户需要显式选择来源、对象域、运行类型、参数类型和调用范围。
- 后端用于自动推断 `parameter_kind`、`parameter_role`、`availability` 的旧函数已经删除，避免以后重新把业务语义写回服务端默认值。
- 前端已经把 `parameter_kind`、`parameter_role`、`availability.scope`、`availability.contexts`、`availability.visibility` 做成可编辑表单。
- 后端保存时已经校验参数 schema，不再允许 API 保存缺少核心语义的半成品参数。
- 前端已经增加 `runtime_type` 表单项，用户必须显式声明参数由 PromQL、转换、作业监控、节点健康、数据源规则或调度规则哪类执行器处理。
- 后端保存时已经要求 `runtime_type` 合法，并校验 `source_kind=prometheus` 必须对应 `runtime_type=promql`，`source_kind=variable` 不能使用 `promql`。
- 后端已经删除按 `usage/source_type` 自动推断 `runtime_type` 的兼容逻辑。缺少 `runtime_type` 的旧配置不会再被静默解释成可执行参数。
- 前端保存不再强制要求 `usage`，`usage` 已降级为可选旧模块索引字段；聚合规则配置改由 `parameter_kind=aggregation_rule` 控制，调度规则配置改由 `runtime_type=scheduler` 控制。
- 平台参数血缘展示已经停止按旧 `usage` 自动塞入所有 job 查询和所有聚合规则；对象字段只展示自身 `generated_by` 显式声明的来源动作。
- `job.id` 的身份来源 selector 已经从 `usage=job_query` 改成显式 `parameter_kind=metric_query`、`runtime_type=job_monitoring`、`source_kind=prometheus`、`subject_type=job` 和 `identity_target_variable=job.id`。
- 平台参数配置包 `configs/platform-variables/variable-patches.json` 已补齐 `runtime_type`，配置文件本身和后端强 schema 保持一致。
- 作业监控运行主链路读取查询参数、对象字段、聚合规则、辅助查询、Top 配置和 Summary 配置时，已经改成按 `parameter_kind / parameter_role / runtime_type / source_kind / subject_type` 查找平台参数，不再用 `usage=job_query/job_table/job_aggregation/job_top/job_summary/job_support_query` 作为运行入口。
- 平台参数后端校验和前端选项已经补上 `top`、`summary` 参数类型，避免配置包里的 Top/Summary 参数无法通过新 schema 保存。
- 平台参数列表 API 已移除 `usage` 筛选入口，改为支持 `parameter_kind`、`parameter_role`、`runtime_type`、`subject_type`、`availability_scope` 和 `availability_context` 这些 schema 筛选。
- 平台参数前端表单已经删除“用途区域”字段，详情摘要改为展示参数类型、角色和调用范围；预览样本也不再输出 `usage` 作为解释标签。
- 引用索引返回字段已经从 `usage_type` 改成 `relation_type`，前端引用表也改为展示“关系”。
- 平台参数配置包已经删除迁移期 `usage` 字段，`job.id` 示例文档也不再保留旧用途字段。
- 数据源发现查询已经改成按 `parameter_kind=discovery_rule`、`runtime_type=datasource`、`source_kind=prometheus` 查找平台参数，不再读取旧 `usage=datasource_discovery`。
- 平台参数采样任务配置已经从 `usages` 筛选改成 `parameter_kinds/runtime_types/subject_types/availability_contexts`。
- 这部分不再作为当前待办；下一步应继续处理数据源、监控模板、告警规则这些定义仍以数据库为源头的问题。

## 8. 启动阶段仍在做业务归一化，边界不够干净

启动时除了 AutoMigrate，还会做一些业务 schema 修正和初始化角色/用户导入。

证据：

- [backend/internal/database/database.go](/root/ops-platform/backend/internal/database/database.go:39)

问题：

- 启动流程承担了太多业务语义修正。
- 如果配置不完整，系统倾向于“自动补齐”，而不是显式失败。
- 这会掩盖配置问题。

### 建议方向

- 启动阶段只做 schema 和基础依赖检查。
- 业务配置迁移改成显式工具或显式导入流程。
- 任何自动补齐都要有清晰边界和报告。

### 当前进度

- 默认角色/管理员初始化导入已经恢复，属于安装阶段配置，而不是运行时自动长出业务实体。
- `admin` 账号的初始化导入已经补上首次强制改密标记，避免初始口令长期可用。
- 数据库初始化层中未被调用的监控模板业务迁移代码已经删除，避免启动流程再次接回旧的业务归一化。
- 仍保留 AutoMigrate、索引修正和 alert schema 归一化，这些属于基础结构修复，不是业务种植。

## 9. 需要把“默认值”从业务语义里剥离出去

平台里仍然大量存在 fallback/default 逻辑。

问题不是 fallback 这个技术本身，而是 fallback 经常被用于填业务语义缺失。

表现包括：

- 登录、任务、平台变量、数据源、监控模板里都有默认值兜底。
- 这些兜底会让“没配置”和“配置就是这样”混在一起。

### 建议方向

- 机制默认值可以保留。
- 业务默认值尽量移到配置文件或显式模板包里。
- 缺失配置应尽量变成显式错误，而不是静默 fallback。

### 当前进度

- 平台参数新建表单已经不再默认注入 `job_table` / `job` / `health` 这类业务语义。
- 保存时会要求显式选择参数来源和对象范围。
- 保存时不再要求旧 `usage` 用途区域，参数是否可调用由 `availability` 表达，参数如何运行由 `runtime_type` 表达。
- 保存时会要求显式选择参数类型、参数角色、调用范围、可用上下文和可见性。
- 后端和预览链路已经不再自动补齐参数元数据，相关默认推断函数已删除。
- 调度任务配置已经不再由后端静默补齐业务默认值，缺少 `source / query / transform / sink / policy` 会作为配置错误暴露。
- 平台参数运行类型已经改为显式 `runtime_type`，后端不再根据 `usage` 或 `source_type` 兜底推断执行器。
- 平台参数来源展开已经改成读取 `generated_by` 和 selector，不再为了展示完整而按旧 `usage` 拼出隐藏来源。
- 作业监控主链路已经不再按旧 `usage` 查询平台参数，运行配置来源转为 schema 字段。
- 平台参数 API 筛选、前端用途展示和预览解释已经不再以 `usage` 为入口。
- 平台参数引用命名和配置包中的迁移字段已经清理。
- 数据源发现和平台参数采样任务也已经切到 schema 字段，不再按旧 `usage` 查询。

## 10. 当前平台的真实问题，不是功能缺失，而是源头不统一

现在平台已经能做很多事：

- 登录
- 资产
- 数据源
- 平台参数
- 监控模板
- 告警规则
- 调度任务
- 审计

但这些能力仍然不是从同一种源头长出来的：

- 有些来自数据库默认记录。
- 有些来自 `configs/`。
- 有些来自前端默认模板。
- 有些来自启动时的归一化。

这就是平台现在最核心的不一致。

## 结论

当前平台最大的问题可以压缩成一句话：

> 平台已经在做“配置化”，但还没有彻底变成“配置文件驱动的平台”。

要改的不是某一个页面，而是整个定义链路：

- 哪些是业务定义。
- 哪些是运行态。
- 哪些该进配置文件。
- 哪些只该进内存。
- 哪些才该进数据库。

## 11. 作业监控历史归档方向

作业监控不能只停留在 Prometheus 实时查询。平台需要分析能力，就必须有历史数据。

但历史数据不能简单理解成“把 Prometheus 全量复制一份”。当前方向是分层：

- PostgreSQL 保存平台业务对象、状态变化事件、异常/终态摘要。
- 后续时序库保存高频资源曲线和分析型指标。
- Prometheus 继续作为实时指标源。

### 当前第一步

已经新增作业归档任务：

- 配置文件：`configs/scheduled-tasks/job_monitoring_archive.json`
- 任务类型：`job_monitoring_archive`
- 默认间隔：60 秒
- 默认保留：7 天

第一版落 PostgreSQL 三类数据：

- `job_currents`：作业当前态。
- `job_events`：状态、原因、健康状态变化事件。
- `job_histories`：终态作业摘要。

这一步只保存业务化后的作业对象和生命周期事件，不保存每 30 秒的原始资源曲线。

### 后续方向

下一阶段接入时序库时，不需要推倒当前实现。归档任务可以继续作为统一采集入口：

- 对象状态、事件、终态摘要写 PostgreSQL。
- CPU、内存、IO、GPU 等高频采样写 VictoriaMetrics / ClickHouse。
- 写入哪些字段、保留多久、采样间隔，都继续走配置。

## 后续建议优先级

1. 把平台参数的来源、用途、可调用范围完全 schema 化。
2. 把登录页、入口权限、401 跳转统一成清晰的 portal 逻辑。
3. 把启动时的业务种植和归一化移出运行流程。
4. 把所有“默认值兜底”重新拆成机制默认和业务配置两类。
