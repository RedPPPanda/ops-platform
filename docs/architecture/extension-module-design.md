# 扩展模块设计与现有功能盘点

> 文档状态：设计与实现同步文档；公共契约、通用评估运行时、作业健康、GPFS 存储和 Slurm OOM Risk 第一版均已接入。旧 GPFS/OOM 执行器不再注册为可调度任务，旧状态表保留作迁移/回滚观察依据。
> 盘点日期：2026-09-14
> 适用范围：GPFS/Slurm 告警、作业健康检测、节点/集群异常分析以及后续不适合做成平台原生功能的附加能力。

## 结论先行

当前平台并不是完全没有扩展基础。它已经具备配置投影、Prometheus 查询、统一调度、告警事件、通知通道、Connector、自动化工作流、持久化运行态和配置诊断等能力。

目前扩展成本高的根因是：这些能力没有通过一套稳定的“扩展契约”连接起来。新增一个特殊告警时，业务语义仍然需要分别落在：

- `scheduled task` 类型注册；
- 配置归一化和校验；
- 独立任务执行器；
- 独立状态模型；
- API/通知调用；
- 有时还包括前端专用字段和页面逻辑。

所以当前状态更准确地说是“配置驱动的模块化单体，带有平台内置扩展运行时”，还不是可以任意安装第三方代码的插件市场。配置已经减少了一部分改动；现在 Provider、Finding、持久化状态、通知和调度也有了公共边界。

建议采用三层渐进方案：

1. **第一层：配置型扩展**。使用统一的扩展清单、数据源、评估规则、输出对象和通知策略。GPFS 阈值类告警已经落在这一层。
2. **第二层：平台内置 Provider**。Slurm OOM 风险、作业健康和 GPFS 存储目前均使用受控的 Provider 接口；复杂关联和完整性判断仍由领域 Provider 负责，但调度、状态、claim、冷却、重试和通知由公共运行时负责。
3. **第三层：进程外扩展**。只有确实需要 Python、第三方二进制、复杂算法或独立发布周期时，才通过 HTTP/gRPC 或受控的本地插件进程接入。暂时不建议直接使用 Go 原生动态库插件。

这意味着以后新增一个附加功能，理想路径应变成：

```text
新增扩展清单/配置
  -> 复用统一调度
  -> 复用数据源与查询适配器
  -> 复用标准 Finding 输出
  -> 复用持久化状态、去重、冷却、重试
  -> 复用通知和工作流
```

只有“新的数据源适配器”或“新的评估算法”才需要新增少量 Go/Python 实现，而不是每次从任务类型到发信逻辑全部重做。

## 1. 当前平台的实际能力

下面的盘点以当前代码为准，而不是以 README 中的长期规划为准。README 提到过 `Python Plugin Runtime`，但仓库中目前没有对应的插件运行时目录、协议或生命周期实现，因此它现在只能视为未来方向，不能当作已经存在的扩展能力。

### 1.1 基础能力盘点

| 领域 | 当前能力 | 主要位置 | 当前评价 |
| --- | --- | --- | --- |
| 配置来源 | `configs/` 下按目录保存数据源、监控模板、平台参数、告警规则、通知通道/策略和定时任务 | [`configs/`](../../configs/)、[`config_modules_registry.go`](../../backend/internal/api/config_modules_registry.go) | 已经具备配置包和模块注册的雏形 |
| 配置投影 | 文件配置投影到 PostgreSQL，记录同步状态、同步事件、依赖和诊断结果 | [`config_projection.go`](../../backend/internal/models/config_projection.go)、[`config_modules_registry.go`](../../backend/internal/api/config_modules_registry.go) | 适合承载扩展清单，但还没有扩展级清单 |
| 数据源 | 集群绑定的 Prometheus 数据源，统一保存 URL、认证、超时和状态 | [`datasource.go`](../../backend/internal/models/datasource.go)、[`datasource_config_store.go`](../../backend/internal/api/datasource_config_store.go) | 可复用，扩展不应直接读取环境变量或自己创建客户端 |
| Prometheus 查询 | 统一的 instant/range 查询接口，作业监控也有 `PrometheusClient` 边界 | [`prometheus.go`](../../backend/internal/jobmonitoring/prometheus.go)、[`datasources_prometheus.go`](../../backend/internal/api/datasources_prometheus.go) | 基础适配器已存在，但查询计划和业务语义仍分散 |
| 平台参数 | PromQL 查询参数、对象身份、字段、派生值、聚合、展示和调度相关定义 | [`platform-parameters.md`](platform-parameters.md)、[`PlatformVariable`](../../backend/internal/models/datasource.go) | 方向正确，但参数执行器种类较多，尚未统一为扩展输入输出 |
| 监控模板 | 指标块、表格、列、绑定范围和展示布局配置 | [`configs/monitoring-templates/`](../../configs/monitoring-templates/)、[`MetricTemplate`](../../backend/internal/models/datasource.go) | 适合做扩展的展示元数据，不适合承载检测状态 |
| 调度器 | 15 秒轮询到期任务，按任务配置的 interval 执行，运行态写入 `scheduled_task_states` | [`scheduler_runner.go`](../../backend/internal/jobs/scheduler_runner.go)、[`scheduler_types.go`](../../backend/internal/jobs/scheduler_types.go) | 调度机制可复用，但任务类型分发仍是硬编码 switch |
| 告警规则 | PromQL/平台参数规则、持续时间、分组、告警状态和事件历史 | [`AlertRule`](../../backend/internal/models/datasource.go)、[`AlertRuleState`](../../backend/internal/models/datasource.go) | 适合简单规则；复杂领域检测目前绕过或部分绕过这条链路 |
| 通知 | 邮件、Webhook、平台消息等通道，通知策略、投递记录、重复发送间隔 | [`AlertNotificationDelivery`](../../backend/internal/models/datasource.go)、[`alert_notifications_dispatch.go`](../../backend/internal/api/alert_notifications_dispatch.go) | 通知基础设施较完整，应成为扩展的统一出口 |
| Connector | 外部邮箱查询、Webhook/HTTP 请求等受控外部接口 | [`integration.go`](../../backend/internal/automation/integration.go)、[`automation_integration.go`](../../backend/internal/api/automation_integration.go) | 已有安全边界和外部接口抽象，可继续扩展能力而不是在告警代码里拼 HTTP |
| 自动化工作流 | 版本化 DAG、节点注册表、表达式、模板、等待、重试、恢复、通知汇总和幂等 | [`automation-workflow-design.md`](automation-workflow-design.md)、[`registry.go`](../../backend/internal/automation/registry.go)、[`executor.go`](../../backend/internal/automation/executor.go) | 适合承载“发现后怎么处理/怎么通知”，还不是通用检测器注册中心 |
| 作业读模型 | 当前作业、历史作业、事件、采样、节点采样和小时汇总 | [`jobmonitoring/`](../../backend/internal/jobmonitoring/)、[`datasource.go`](../../backend/internal/models/datasource.go) | 已有稳定数据产品边界，扩展应读取它或明确声明读取 Prometheus 原始时序 |
| 用户信息 | 用户邮箱同步/映射和 Connector 查询 | [`user.go`](../../backend/internal/models/user.go)、[`integration.go`](../../backend/internal/automation/integration.go) | 可复用；扩展不应维护自己的邮箱映射 |
| 运行态与并发 | 任务运行记录、工作流幂等键、通知批次、部分数据库 claim/lease | [`AutomationWorkflowRun`](../../backend/internal/models/automation_workflow.go)、[`notification_batch.go`](../../backend/internal/automation/notification_batch.go) | 已有基础，但特殊告警状态模型还没有统一 |
| 前端模块 | 监控、告警中心、调度任务、自动化工作流等页面按业务模块组织 | [`frontend/src/modules/`](../../frontend/src/modules/)、[`frontend/src/views/`](../../frontend/src/views/) | 页面组织可复用；还没有“扩展贡献页面/字段/动作”的机制 |

### 1.2 当前配置驱动的边界

现在的配置驱动主要解决了以下问题：

- PromQL、指标名、集群选择、采样周期、归档 TTL、通知通道和邮件文案可以放到配置文件。
- 配置文件可以投影到数据库，并由诊断模块检查依赖和格式。
- 自动化工作流可以通过节点、参数、连线和模板调整通知流程，而不必改 Go 代码。
- GPFS 和 Slurm OOM 的阈值、周期、冷却、重试、PromQL 模板等已经可以配置。

但以下内容仍然由代码决定：

- 某种任务类型需要哪些配置字段以及这些字段如何归一化；
- 查询结果如何关联、聚合、转换和识别对象；
- 状态表如何设计、何时进入冷却、如何 claim；
- 失败后如何重试以及发送成功后更新哪一行状态；
- 某些领域事件如何进入自动化工作流；
- 前端如何识别某类对象和某类健康状态。

因此，“把 PromQL 写入 JSON”本身还不等于扩展化。扩展化要把**算法之外的公共生命周期**也抽出来。

## 2. 现有附加功能盘点

### 2.1 已经适合作为平台核心的能力

这些能力是多数附加功能都会使用的公共基础，不应随某个插件复制：

| 能力 | 说明 |
| --- | --- |
| 集群/节点资产 | 提供 `cluster_id`、节点、角色、集群代码和权限范围。 |
| Prometheus 数据源 | 提供连接、认证、超时、集群绑定和查询协议。 |
| 平台参数/监控模板 | 提供可复用的指标语义和页面展示配置。 |
| 定时任务 | 提供周期、超时、运行状态、失败计数和配置来源。 |
| 告警状态/事件/投递 | 提供事件历史、通知策略、发送记录和审计。 |
| 通知通道/Connector | 提供邮件、Webhook、邮箱查询及开发/正式环境边界。 |
| 工作流 | 提供通知前后的上下文加载、模板、条件、等待和聚合。 |
| 配置投影/诊断 | 提供配置依赖、错误分类、同步状态和显式同步。 |
| 作业和存储读模型 | 提供业务对象查询、历史留存和页面统一读取。 |

### 2.2 当前更像“扩展”的能力

| 功能 | 当前实现形态 | 需要保留的业务语义 | 适合作为扩展的原因 |
| --- | --- | --- | --- |
| 作业闲置/超额/GPU 异常 | 平台参数和告警规则部分配置化；作业健康投影、健康事件触发和邮箱工作流存在专用逻辑 | 低利用窗口、持续超额、GPU 异常、作业状态和证据窗口 | 不是所有平台用户都需要；规则和文案经常按集群/团队变化 |
| Slurm OOM Risk | 扩展 Provider 使用专用 PromQL 组合查询适配器；公共运行时负责 Finding、JobID 状态、claim/冷却/重试和通知 | 近期 10 分钟趋势、未来 40 分钟预测、节点整体风险、RUNNING、`array_display_id` | 算法属于 HPC 领域扩展，但不再复制调度/状态/通知基础设施 |
| GPFS 用户存储用量 | 扩展 Provider 读取已有归档数据；公共运行时负责阈值 Finding、状态、claim/冷却/重试和通知 | `(cluster, user)` 语义、>= 0.8、低于阈值后重新 armed、实际发送成功后记状态 | 是用户/存储策略，现已作为配置型 Provider 接入公共扩展运行时 |
| 节点/Slurm 异常检测 | 现有监控参数、旧版对比/语义审计和节点健康逻辑分散在监控 API 中 | exporter 异常、节点健康、Slurm 状态和数据质量 | 依赖集群 exporter 约定，适合按集群安装或停用 |
| GPFS IO 归因 | 专用查询和峰值归因代码 | GPFS、网络、作业/进程关联及峰值解释 | 业务数据域较窄，且查询模型可能随采集器变化 |
| 用户登录/账号审计 | 定时 Prometheus 查询、快照和会话归档 | 登录节点、用户会话、僵尸进程、最后登录 | 更像可选审计扩展，而非所有环境都必须开启 |
| 外部脚本/分析接口 | 自动化工作流中的 `http_request` Connector | 外部查询、分析、回调、结果解释 | 外部系统变化不应直接进入平台核心包 |

### 2.3 Slurm OOM Node Risk 的 Shadow 接入边界

Slurm OOM 的节点级预测风险现在作为现有 OOM Provider 的 Shadow supplement 接入，
不是新的 scheduled task、Finding、State Store 或 Notification Store。它与原有的
Job 级 OOM 预测共用一次 Provider 数据快照和 5 分钟 `extension_evaluation` 调度，
但使用独立的 Shadow rule/object namespace，因此不会改变当前 legacy/active Job
告警的 State、Cooldown、Dedup 或 Sender 行为。

节点级事实和状态链路为：

```text
Prometheus node usage at now and now-10m
  + current reliable RUNNING Job cgroup memory
  + existing 20m/20m predictive result
        -> Predictive / Critical classification
        -> (cluster_id, node, instance) ObjectIdentity
        -> D2 node incident in extension_states shadow namespace
        -> affected_jobs / affected_users + contributor_jobs diagnostics
        -> theoretical (cluster,user) Critical notification plan
```

第一版冻结的 Critical 条件是当前节点使用率至少 90%，并且最近 10 分钟上升至少
5 个百分点。Predictive 只记录检测结果、State 和诊断信息；它不会进入普通用户实时
通知。Critical 的 audience 是该节点当前可靠 `RUNNING` 作业对应的全部用户；
`contributor_jobs` 只是按内存和增长趋势排序的解释信息，不是 OOM 责任认定。

Incident 的 `ObjectIdentity` 由 `cluster_id + node + instance` 通过
`ObjectDescriptor.identity_fields` 规范化生成；每次生命周期有独立的稳定
`incident_id`。同一 Incident 内用户只进入一次理论通知，Job 变化或 contributor
排名变化不会重建 Incident；新用户在 Incident 仍 active 时可以加入一次通知。
Incident 只有连续两个无风险周期、且生命周期中可靠节点使用率曾降到 80% 以下时才
关闭。缺少完整节点查询、节点映射或运行态信息时不推断恢复，也不生成新的可靠 audience。

Incident 状态保存在现有 `extension_states`，对应数据中的关键字段包括：
`incident_id`、`state`、`incident_started_at`、`last_risk_at`、`no_risk_cycles`、
`recovered_below_80`、`affected_jobs`、`affected_users` 和 `notified_users`。
Shadow supplement 记录同时保存 `predictive`、`critical`、节点 10 分钟百分点变化、
contributor 排名、理论 batch 以及数据质量信息。该状态不是活动生产通知状态；本阶段
不调用 Sender，也不接管旧 OOM/GPFS 的 State 或 Notification。

5 分钟轮询不能稳定提前识别极快速的内存耗尽。历史回放中 Critical-only 的 25 个
漏报有 15 个属于 `too_fast_to_warn`，不应为了覆盖这些事件而大幅降低 Critical
阈值。Slurm accounting 的 `end_observed_at` 不是 kernel OOM 精确时间，
`node_ext_node_vmstat_oom_kill` 只能作为节点级证据，不能直接归因到某个 Job。

Node Risk Shadow 的运行观测使用独立的 append-only
`extension_shadow_supplement_observations` 诊断表，记录每轮执行摘要、节点遥测、Incident
快照和 OOM 关联验证事件。它只用于详情页、24h/7d/14d 汇总和生命周期审计，不替代上述
`extension_states`，也不参与 Rule、D2、Cooldown、Dedup 或 Notification 决策。只有在
`vmstat_oom_kill` 计数跨两个完整观测周期出现增量时，才生成
`probable_node_oom`；缺少连续样本不作推断。

### 2.3 目前重复的代码形态

以 GPFS 和 Slurm OOM 为例，它们都需要：

```text
配置读取
  -> source/query/transform/sink/policy 校验
  -> 定时遍历集群或业务对象
  -> 查询/读取数据
  -> 判断数据是否有效
  -> 计算业务结果
  -> 读取并更新持久化状态
  -> claim/retry/cooldown
  -> 找邮箱/组装内容/发送
  -> 成功后更新状态
```

迁移前只有中间的业务判断不同，但外围流程分别写在：

- [`task_catalog.go`](../../backend/internal/jobs/task_catalog.go)；
- [`task_config_normalization.go`](../../backend/internal/jobs/task_config_normalization.go)；
- [`scheduler_runner.go`](../../backend/internal/jobs/scheduler_runner.go) 的任务分发；
- [`task_executor_storage_quota_alert.go`](../../backend/internal/jobs/task_executor_storage_quota_alert.go)；
- [`task_executor_slurm_oom_risk_alert.go`](../../backend/internal/jobs/task_executor_slurm_oom_risk_alert.go)；
- [`storage_quota_alert.go`](../../backend/internal/api/storage_quota_alert.go)；
- [`slurm_oom_risk_alert.go`](../../backend/internal/api/slurm_oom_risk_alert.go)；
- 两个专用状态模型和数据库迁移列表。

现在 GPFS/OOM 的活动调度入口已经统一为 `extension_evaluation`；旧专用执行器和旧状态模型仍保留在代码/数据库中，是为了让迁移有可验证的回滚窗口，不再作为当前配置的执行通路。切换完成后应观察一段时间，再单独做旧表清理。

## 3. 根因：缺少的不是单个工具，而是扩展 SPI

目前平台缺少一组稳定的扩展 SPI（Service Provider Interface，扩展服务接口）。至少需要统一以下问题。

### 3.1 扩展身份和版本

当前 `scheduled task type`、告警规则 key、通知 workflow key 和状态表身份是不同概念，缺少一个共同的 `extension_key`。因此无法统一回答：

- 这个功能是谁提供的？
- 当前版本是什么？
- 它依赖哪些数据源、平台参数、Connector 和通知通道？
- 它是否可用、是否健康、是否有配置错误？
- 升级后状态数据是否兼容？

### 3.2 标准输入输出

各个功能都返回自己的结构体，通知代码也直接读取自己的结构体。缺少统一的检测结果对象，导致通用状态、去重和通知无法自然复用。

### 3.3 状态和并发的公共服务

GPFS 的“低于阈值重新激活”、OOM 的“JobID 12 小时冷却”、工作流的“通知批次 claim”本质上都属于持久化状态和投递控制，但目前分散在多个模型和实现中。

### 3.4 能力访问边界

扩展目前容易直接依赖 `database.DB`、具体模型和具体 API 函数。这样扩展虽然能快速完成，却不能在不改平台内部实现的情况下替换数据源、测试或迁移到外部进程。

### 3.5 配置 Schema 和执行器注册

任务元数据、配置归一化、执行器分发是三套注册逻辑。增加一种任务通常需要修改列表、switch、normalizer、默认配置和执行文件，而不是注册一个完整的扩展描述。

### 3.6 UI 和对象语义

通用告警中心可以展示事件，但对象跳转、字段解释、详情面板和操作按钮仍可能按字段名或功能名写在页面中。扩展如果不能声明对象类型、稳定 ID、详情链接和证据字段，就会继续推动前端增加专用分支。

## 4. 网络上成熟方案的共同做法

这里不建议直接复制某个产品，而是提取它们解决“扩展成本”和“可靠运行”的共同结构。

### 4.1 Prometheus + Alertmanager：检测与通知分离

Prometheus 负责根据规则产生告警，Alertmanager 负责去重、分组、路由、静默和抑制。Alertmanager 的 `group_by`、`group_wait`、`group_interval` 和 `repeat_interval` 都是通知层配置，而不是指标查询本身的一部分。[^1][^2]

可以借鉴：

- 检测器只负责回答“哪些对象命中了什么规则，以及证据是什么”；
- 通知层根据稳定标签/身份分组，而不是让每个检测器自己发一封邮件；
- `cluster_id`、`object_key`、`rule_key` 等稳定标签同时用于去重、分组和追踪；
- 静默、重复间隔、收件人和通道属于公共通知策略。

不能直接照搬：

- 本项目的 GPFS 迟滞、OOM 数据覆盖完整性、Job 生命周期和邮箱查询需要业务状态，单靠普通 Prometheus 告警规则表达不够；
- 当前数据源已经由平台统一管理，不能为每个扩展再嵌入一套 Alertmanager 配置和发送系统。

### 4.2 OpenTelemetry Collector：组件 + Pipeline + 配置装配

OpenTelemetry Collector 将能力拆成 receiver、processor、exporter、connector 和 extension；Pipeline 在配置中组合这些组件，启动时根据配置构造执行链。它还提供 Builder，用 manifest 指定要编译进某个发行版的组件。[^3][^4][^5]

可以借鉴：

- 用稳定的组件角色拆分输入、转换、输出和辅助能力；
- 用 `type/name` 形式的实例 key，允许同一类组件存在多份配置；
- 用配置描述执行链，而不是为每条链写一套主循环；
- 让“核心运行时”和“按部署组装的组件集合”分离。

不建议直接引入：

- Collector 面向遥测数据吞吐，本项目还要处理业务对象、数据库状态、通知冷却和权限；
- 不需要为了复用名词而把平台改造成通用遥测 Collector。

### 4.3 Grafana Plugin：清单、能力、前后端和生命周期

Grafana 将插件分成 app、data source、panel 等类型，并用 `plugin.json` 声明身份、类型、依赖和后端能力。带后端的插件由 Grafana 作为子进程启动，通过 RPC/gRPC 通信，并可以提供查询、资源、健康检查、指标和流式能力。[^6][^7]

可以借鉴：

- 插件必须先有 manifest，再声明能力和依赖；
- 前端扩展、后端扩展和数据源扩展是不同能力，不要设计成一个无限大的接口；
- 让插件拥有健康检查和运行指标；
- 允许一个扩展包同时提供检测、详情页面和数据源适配，但通过明确 capability 连接，而不是互相直接引用内部实现。

### 4.4 HashiCorp go-plugin：进程级隔离与协议版本

HashiCorp 的 `go-plugin` 通过启动子进程并使用 RPC/gRPC 通信，支持跨语言、协议版本协商、日志转发和校验；其文档也明确区分了 host 进程和 plugin 进程，并说明共享库方式虽然性能更高，但有独立的限制和安全取舍。[^8][^9]

可以借鉴：

- 外部扩展应围绕小而稳定的协议，而不是暴露平台数据库和内部 Go 类型；
- 协议版本必须显式管理；
- 插件崩溃不能拖垮平台主进程；
- 插件只能获得明确授予的能力和数据。

对本项目的建议：

- 目前的 GPFS、OOM 和作业健康功能先使用平台内置 Provider，降低部署复杂度；
- 将来需要 Python 或独立发布时，优先采用本地 HTTP/gRPC sidecar 或受控进程；
- `go-plugin` 可以作为进程托管实现的候选库，但不应成为第一阶段的强制依赖。

## 5. 建议的目标架构

### 5.1 分层关系

```text
┌────────────────────────────────────────────────────────────┐
│ Extension Manifest / Config Package                         │
│ key、version、依赖、配置 schema、调度、UI 元数据            │
└───────────────────────────┬────────────────────────────────┘
                            │ validate / project
┌───────────────────────────▼────────────────────────────────┐
│ Extension Registry                                           │
│ declarative provider / builtin provider / external provider │
└───────────────────────────┬────────────────────────────────┘
                            │ scheduled run
┌───────────────────────────▼────────────────────────────────┐
│ Core Runtime                                                 │
│ source adapter → normalize → evaluate → publish findings   │
└───────────────────────────┬────────────────────────────────┘
                            │
             ┌──────────────▼──────────────┐
             │ Finding / State Service      │
             │ identity、状态、claim、重试、冷却 │
             └──────────────┬──────────────┘
                            │
             ┌──────────────▼──────────────┐
             │ Notification / Workflow     │
             │ group、recipient、template、channel │
             └──────────────┬──────────────┘
                            │
             ┌──────────────▼──────────────┐
             │ Event / Delivery / UI       │
             │ 审计、消息中心、对象跳转、详情 │
             └─────────────────────────────┘
```

### 5.2 平台核心和扩展的职责

| 能力 | 平台核心负责 | 扩展负责 |
| --- | --- | --- |
| 调度 | 周期、超时、任务 lease、恢复、运行记录 | 声明周期和依赖 |
| 数据源 | Prometheus/数据库/HTTP Connector 的访问边界 | 选择要使用的已授权数据源和查询模板 |
| 数据处理 | 标准化时间、数值、NaN/Inf、错误分类和数据质量状态 | 领域关联、计算和风险/异常判断 |
| 结果 | Finding 身份、状态、事件、稳定 dedup key | `rule_key`、证据和领域详情 |
| 状态 | 持久化、并发 claim、冷却、重试、保留和迁移 | 状态 schema、状态转换条件 |
| 通知 | 收件人解析、聚合、模板、通道、投递记录和幂等 | 标题、正文变量、通知级别和是否通知的策略参数 |
| UI | 通用列表、状态、时间、证据、跳转和权限 | 可选的详情 schema、专用页面或操作声明 |
| 安全 | 权限、Connector 白名单、资源/时间限制、审计 | 声明所需 capability，不直接拿数据库连接 |

### 5.3 扩展清单建议

以下是设计草案，不是当前必须立即落地的最终 JSON。重点是字段职责，不是字段名称不可变。

```json
{
  "key": "slurm-oom-risk",
  "version": "1.0.0",
  "name": "Slurm 作业内存耗尽风险",
  "runtime": "builtin",
  "provider": "slurm_oom_risk",
  "enabled": true,
  "schedule": {
    "interval_seconds": 300,
    "max_run_seconds": 900
  },
  "dependencies": {
    "capabilities": ["prometheus.query", "notification.send", "user.email.lookup"],
    "data_source_types": ["prometheus"]
  },
  "scope": ["cluster", "job", "user"],
  "output": {
    "object_type": "slurm_job",
    "identity": ["cluster_id", "job_id"],
    "display_id": "array_display_id",
    "finding_state": ["normal", "risk", "no_data"]
  },
  "ui": {
    "detail_route": "job-monitoring",
    "detail_query": {"cluster_id": "{{ cluster_id }}", "job_id": "{{ job_id }}"}
  }
}
```

GPFS 扩展应使用不同的 identity。`quota_scope` 必须由 exporter 明确声明为 `filesystem` 或 `fileset`；平台不再通过 `fileset=""` 推断 scope，也不把 filesystem-level quota 自动映射为 `root`。filesystem-level quota 应为 `quota_scope=filesystem` 且 `fileset=""`，fileset-level quota 应为 `quota_scope=fileset` 且带有非空 fileset：

```text
cluster_id + filesystem + fileset + object_type + object_name
```

如果通知按用户聚合，则在 notification policy 中声明 `(cluster, user)` 作为分组键；不能把“状态对象的唯一键”和“邮件聚合键”混成一个字段。

### 5.4 统一 Finding 契约

每个检测器最终都应输出平台可理解的 Finding，而不是直接发邮件。建议至少包含：

```json
{
  "extension_key": "slurm-oom-risk",
  "rule_key": "memory-exhaustion-risk",
  "cluster_id": 25,
  "object_type": "slurm_job",
  "object_key": "123456",
  "display_id": "123456_7",
  "subject_type": "user",
  "subject_key": "alice",
  "state": "active",
  "severity": "warning",
  "dedup_key": "slurm-oom-risk:25:123456_7",
  "observed_at": "2026-09-11T10:00:00Z",
  "evidence": {},
  "links": [],
  "message": "根据近期内存增长趋势判断未来存在内存不足风险"
}
```

约束如下：

- `object_key` 是状态和去重使用的稳定业务标识；Slurm 数组任务使用 `array_display_id`，内部任务号只作为查询关联字段或 evidence，不作为用户看到的主 ID。
- `cluster_id` 必须进入身份。不能只使用 `job_id`，因为不同集群的任务号可能相同。
- `state=no_data` 表示本轮不能可靠确认，不应被当成正常或风险，也不应清除之前的新鲜状态。
- 缺少对象、用户、节点映射或关键时间覆盖时，扩展返回数据质量结果，不猜测字段。
- `evidence` 用于解释和通知展示，不能反过来成为另一个未经声明的事实源。
- `links` 由扩展声明对象类型和参数，前端通过通用路由解析；不再按标题或字段名写大量跳转分支。

### 5.5 持久化状态建议

当前 `StorageQuotaAlertState` 和 `SlurmOOMRiskAlertState` 已经能满足现阶段需求，不建议为了设计统一而立即删除或改写。长期可新增一个受控的通用状态模型，或者先抽出同样的 Repository/Service 接口：

```text
extension_key
rule_key
cluster_id
object_type
object_key
subject_key
state_schema_version
state_json
last_observed_at
last_notification_at
next_retry_at
claim_id
claim_expires_at
last_error
created_at / updated_at
```

唯一性应由业务身份决定，例如：

```text
(extension_key, rule_key, cluster_id, object_type, object_key)
```

状态服务应提供类似以下原子操作，而不是让每个扩展直接拼“查询后再更新”：

```text
GetOrCreate(identity)
Observe(identity, observation)
ClaimNotification(identity, now, lease)
MarkNotificationSucceeded(identity, delivery_id, sent_at)
MarkNotificationFailed(identity, next_retry_at, error)
ReleaseExpiredClaims(now)
```

其中 `ClaimNotification` 必须在数据库唯一键、行锁或条件更新保护下执行。邮件成功后才写 `last_notification_at`；失败只写重试状态，不能把失败误当成冷却起点。

### 5.6 调度任务注册方式

现有 scheduler 可以保留，但建议把当前的“任务元数据列表 + normalizer switch + executor switch”演进为 Handler Registry：

```go
type TaskHandler interface {
    Type() string
    Manifest() extensions.Manifest
    Normalize(config models.JSONB) (models.JSONB, error)
    Execute(context.Context, extensions.TaskRequest) (extensions.TaskResult, error)
}
```

第一阶段先落地了兼容边界：调度任务通过 `TaskHandler` 注册到 Registry，Registry 同时提供任务类型、扩展 manifest、配置归一化和执行入口。现在 GPFS/OOM 的配置也已经切换为通用 `extension_evaluation`，业务 Provider 与数据源适配器进入统一运行时；旧专用执行器不再注册，专用状态表只作为迁移后的观察/回滚依据保留。

平台核心只负责：

- 读取配置并生成任务视图；
- 根据 `Type()` 找到 handler；
- 建立超时、运行态、lease 和日志；
- 统一记录成功/失败。

对于新扩展，优先使用一个通用的 `extension_evaluation` 任务类型：

```json
{
  "type": "extension_evaluation",
  "config": {
    "extension_key": "gpfs-storage-quota",
    "profile": "default"
  }
}
```

这样 GPFS/OOM 等功能的业务差异落在扩展 Provider 或声明式规则中，而不再为每个功能新增一个 scheduler type。当前 `job_health_alert`、GPFS 和 OOM 配置都使用 `extension_evaluation`；历史专用任务类型不再作为活动 Handler，只保留常量/旧代码用于迁移期诊断。新 Provider 可以复用同一个调度入口，并在配置中声明依赖模块。

## 6. 三种扩展运行模式

### 6.1 Declarative：配置型扩展

适用于：

- 单个或少量指标查询；
- 简单阈值、持续时间、迟滞、分组和通知；
- 不需要复杂跨对象关联。

典型步骤：

```text
query -> sample normalization -> group_by -> condition -> finding
```

GPFS 存储用量的基础阈值、冷却和 `(cluster,user)` 聚合可以尽量向这一层靠拢；其特殊的“低于阈值重新 armed”仍由公共状态策略表达，不要每个扩展自行实现。

### 6.2 Builtin Provider：平台内置算法扩展

适用于：

- 多个 PromQL 结果需要关联；
- 需要检查样本覆盖、作业生命周期、节点映射或数据质量；
- 算法需要性能和严格类型保证。

Slurm OOM 风险属于这一类。Provider 只实现“如何从已授权输入得到 Finding”，不负责：

- 启动 goroutine 或自行计时；
- 直接发送邮件；
- 自己维护全局冷却 map；
- 自己绕过标准状态和投递记录。

### 6.3 External Provider：进程外扩展

适用于：

- 需要 Python/Rust/第三方二进制；
- 需要独立发布和回滚；
- 可能崩溃、依赖重或需要单独资源限制；
- 需要由其他团队维护。

平台向外部 Provider 暴露版本化的请求/响应协议，例如：

```text
Evaluate(request) -> findings, data_quality, logs, metrics
Health() -> status, version, capabilities
```

外部 Provider 不直接连接平台 PostgreSQL，不直接读取未授权数据源，不直接调用 SMTP。它通过平台发放的 capability 或 Connector 完成受控访问。

## 7. 现有功能的迁移建议

| 现有功能 | 第一步 | 第二步 | 最终归属 |
| --- | --- | --- | --- |
| GPFS 存储告警 | 已保留现有归档数据源和阈值语义，迁移旧状态到 `extension_states` | Provider 输出低于阈值/已 armed/active/firing Finding，公共层负责 claim、冷却、重试和投递 | `gpfs-storage-quota` builtin/config-driven extension |
| Slurm OOM Risk | 已保留当前 Grafana 对齐的 PromQL、数据覆盖检查和 `array_display_id` 语义 | Provider 输出每个 JobID Finding，公共层负责多节点合并后的状态、用户聚合、claim、冷却和投递 | `slurm-oom-risk` builtin provider |
| 作业闲置/超额/GPU | 保留 `job.health` 读模型和 AlertEvent 产生逻辑 | 已由 `job-health-alert` Provider 将活动事件转成 Finding，公共运行时负责状态、冷却、用户聚合和通知；旧工作流/通用分发跳过扩展所有权事件 | `job-health-alert` builtin Provider |
| 节点/Slurm 异常 | 先把现有变量和节点健康结果整理成统一对象身份、数据质量和证据 | 将旧版 compare/audit 逻辑收敛到 provider | `node-health` / `slurm-health` extension |
| GPFS IO 归因 | 先只整理查询输入、输出对象和证据 schema | 需要时接入通用详情页和事件 | `gpfs-insights` optional extension |
| 工作流通知 | 不迁移为扩展专用实现 | 作为所有扩展的公共动作层 | 平台核心 capability |

迁移时不建议同时做以下事情：重写所有前端页面、删除已有专用状态表、把所有平台参数重新命名、把单体拆成微服务。先把公共契约落地并通过一两个真实扩展验证，才有依据决定后续迁移范围。

## 8. 如何减少以后每次更新的工作量

### 8.1 新增“同类型规则”时

例如新增一个 GPFS 文件数阈值告警，理想上只需要：

1. 新增或引用平台参数/查询；
2. 新增扩展规则配置；
3. 选择状态策略（阈值、迟滞、冷却、最小重试间隔）；
4. 选择通知通道和模板；
5. 做配置诊断和场景测试。

不应再新增独立的 scheduler type、独立的邮箱发送函数和独立的状态表。

### 8.2 新增“同类数据源”时

例如未来接入一个 GPFS REST API 或 Slurm accounting API，只新增 source adapter/Connector，把输出转换成统一 observation；评估器和通知层不应知道具体 HTTP 协议。

### 8.3 新增“复杂算法”时

例如新增 GPU ECC 风险预测，只新增 Provider：

- 声明输入变量和权限；
- 输入做完整性校验；
- 输出统一 Finding；
- 由平台处理状态、通知、审计和 UI 链接。

### 8.4 新增“外部团队维护功能”时

把扩展包和平台核心分开发布：manifest、版本、协议、健康检查、能力声明和配置独立管理。平台只升级公共 SDK/协议，不必为每个团队的业务逻辑修改主仓库。

## 9. 实施顺序

### 9.0 第一阶段已落地：公共契约和兼容 Registry

当前代码已经完成第一阶段的基础实现，位置为 [`backend/internal/extensions/`](../../backend/internal/extensions/)：

- `Manifest`：扩展 key、版本、运行形态、Provider、依赖和 capability，并进行基本契约校验；
- `Provider` / `EvaluationRequest` / `EvaluationResult`：面向下一阶段的 Finding 输出契约；
- `Finding` / `FindingIdentity` / `DataQuality`：统一对象身份、去重键、证据、链接和数据质量表达；
- `StateStore` / `NotificationSender` / `MetricsQuerier`：扩展只使用受控能力，不直接拿数据库、SMTP 或 Prometheus 客户端；
- `TaskRegistry` / `TaskHandler`：现有 scheduler 的兼容迁移接口。

现有所有定时任务已经通过 [`task_registry.go`](../../backend/internal/jobs/task_registry.go) 注册。任务名称、扩展 key、版本、依赖、capability、配置归一化和执行函数由注册项统一描述；调度器和配置归一化不再维护原来的执行 `switch`。`/api/v1/system/tasks/types` 返回的任务类型元数据也会包含扩展 key、版本、运行时和 capability。

后续内置扩展在应用启动阶段调用 `jobs.RegisterTaskHandler(...)` 即可注册任务；注册表会拒绝重复任务类型或重复扩展 key。外部进程扩展不会直接调用这个 Go 注册函数，而是等 Finding/Health/Capability 协议稳定后通过版本化 HTTP/gRPC 协议接入。

需要明确：旧 GPFS/OOM 状态表没有在切换时删除。切换前的数据已幂等导入 `extension_states`，以保留已有发送时间、序号、重试和 GPFS armed 语义；旧表只作为观察/回滚窗口，不再由当前调度任务写入。

### 9.1 第二阶段已落地：通用评估运行时和作业健康迁移

当前已经具备一条可运行的 Provider 链路：

```text
scheduled task(extension_evaluation)
  -> provider registry
  -> Evaluate() -> Finding + DataQuality
  -> extension_states 原子 Observe/Claim
  -> 按逻辑用户聚合 NotificationRequest
  -> 平台通知适配器
  -> 成功后写入通知时间，失败写入最小重试时间
```

具体实现包括：

- `extension_evaluation` 是通用调度入口；配置使用 `extension_key` 和 `dependency_keys` 选择 Provider 与依赖，不再为每个 Provider 复制 scheduler 分发逻辑。
- Provider 不持有 GORM、邮件客户端或 Prometheus 客户端；作业健康数据读取和原有通知模板分别通过 Runtime capability 适配，便于以后替换数据源或接入进程外 Provider。
- `extension_states` 是平台持有的持久化状态表，唯一身份为扩展、规则、集群、对象类型和对象键；通知 claim 使用数据库行锁和过期 lease，服务重启后状态仍有效。
- `JobHealthProvider` 读取现有活动 `AlertEvent` 和当前作业读模型，不重新发明闲置/超额判断；它只把可确认的 RUNNING 作业转换为 Finding。作业详情、图表和邮件正文复用了原自动化通知内容构造器。
- 同一用户、同一集群本轮的多个作业合并成一封通知；同一作业的冷却状态仍按 Finding 身份保存。旧自动化工作流和通用告警分发会识别 `notification_owner=extension`，因此不会和 Provider 重复投递。
- GPFS/OOM 已使用同一个平台通知适配器和 `extension_states`。GPFS Provider 仍读取已有 `storage_quota_samples`，保留 `>= threshold`、低于阈值重新 armed 和 7 天冷却；OOM Provider 仍使用配置中的六段 PromQL、10 分钟趋势、40 分钟预测、样本覆盖和 RUNNING/`array_display_id` 校验。旧专用评估器和状态表暂未物理删除，但已经从当前任务注册/配置链路移除。

这一步仍然是平台内置 Provider，不是任意第三方代码加载器。后续如果需要 Python/Rust 或独立发布，再在这套 Finding/Notification/Health 契约外加进程外协议；不会让外部模块直接访问数据库或邮件系统。

### 9.1.1 管理面：平台外壳与扩展贡献分离

扩展管理页现在以 `ManagementRegistry` 为唯一发现入口。注册项复用 Provider 的 `Manifest` 身份，并可声明配置适配器、运行状态适配器和执行绑定；`scheduled_task` 只是当前 GPFS/OOM/作业健康使用的一种执行绑定，不是 Extension 的身份模型。

平台 Handler 只负责注册项列表、公共运行态、Shadow、Notification Outcome、权限和持久化接口，不按扩展 key 分支。GPFS/OOM 的配置转换、字段校验、默认值和专属运行状态位于各自管理适配器。前端的 `ExtensionDetail` 只提供公共详情外壳，配置和专属运行信息通过扩展贡献注册表加载；没有专属编辑器的扩展使用只读通用编辑器。

因此新增第三个扩展时，只需在扩展装配点注册 Provider/管理适配器，必要时增加该扩展自己的配置编辑器或运行状态组件；不需要修改扩展平台首页、通用路由、通用详情页或管理 Handler。

### 9.1.2 当前阶段的实例边界：single implicit instance

第一阶段暂不引入独立的 `ExtensionInstance` 实体、`instance_id` 或实例管理 API。当前 `ManagementRegistry` 中的一条注册项代表一个 Extension Definition；它可以声明一个当前使用的执行绑定，现有配置型扩展的实际配置由该绑定关联的 `scheduled_task` 承载，因此页面上的配置和运行状态是该 Definition 的 single implicit instance（单一隐式实例）投影。

这意味着当前模型可以让一个扩展配置覆盖其既有的集群/作用域范围，但不能为同一个 Definition 同时维护多份相互独立的配置、调度、状态和通知冷却。例如，不能仅依靠复制 URL 或重复注册同一个 key 来表达两份独立实例；`extension_states`、Shadow Validation 和 Notification Outcome 目前也没有 `instance_id` 维度。后续若需要同一扩展的多实例，需在 Definition 之下增加显式 Instance、实例级 trigger binding、配置作用域和状态/通知身份迁移；这属于后续演进项，不是第一阶段的一部分。

`scheduled_task` 在当前阶段只是这个隐式实例的 trigger binding 和配置载体，不等同于 Extension Definition，也不限制未来出现事件驱动、API 触发或只读扩展。

### 9.1.3 配置 Schema 与通用编辑器

第二阶段将配置编辑的字段描述从 Vue 专属组件迁移到扩展管理适配器贡献的 `ConfigSchema`。公共契约位于 [`backend/internal/extensions/management.go`](../../backend/internal/extensions/management.go)，GPFS/OOM 的 Schema 位于 [`builtin/management.go`](../../backend/internal/extensions/builtin/management.go)，前端由 [`GenericConfigEditor.vue`](../../frontend/src/extensions/GenericConfigEditor.vue) 消费 [`/api/v1/system/extensions`](../../backend/internal/jobs/extension_platform_handlers.go) 返回的 `config.schema`。

Schema 中的 `field.key` 是稳定的运行时配置契约；`label`、`description`、`placeholder`、`unit`、`order`、`group` 和 `visible_when` 是展示元数据。后端 Schema 校验只提供公共的类型、范围、枚举和未知字段检查，扩展自己的 Management Adapter 仍负责最终业务校验、配置转换和 Runtime 语义。因此新增 Schema 字段不能自动创造新的检测能力，也不能替代 Provider、Rule、State 或 Notification 逻辑。

当前第一版支持 `string`、`number`、`integer`、`boolean`、`percentage`、`duration` 和 `enum`，并支持最小/最大值、必填、只读、简单条件显示。GPFS 和 OOM 均使用 `editor_mode=generic`；`editor_mode=custom` 和 `config_editor` 仅作为未来复杂扩展的保留能力，当前没有必要的专属配置字段。

本阶段不持久化管理员对 Schema 展示元数据的在线覆盖。Schema 默认元数据与运行时配置已经分离，未来可以在 ManagementRegistry 到 API 的解析层增加受控的 metadata override 合并，而无需改变配置 key 或 Runtime。当前新增第三个简单扩展只需在扩展装配点注册带有 `ConfigSchema` 的 Management Adapter；不需要修改平台首页、通用路由、`ExtensionDetail` 或通用管理 Handler。

### 阶段 0：冻结当前基线（已完成）

- 本设计文档作为讨论稿；
- 已保存旧状态并在切换前完成旧任务基线检查；
- 为每个附加功能补齐“对象身份、数据源、状态表、通知出口、UI 入口、依赖”的盘点表；
- 明确哪些是平台事实，哪些是扩展配置，哪些是派生结果。

### 阶段 1：抽公共契约，不改变业务行为

建议新增的最小公共边界：

- `ExtensionManifest`；
- `ExtensionProvider`；
- `Observation`/`Finding`；
- `StateStore`；
- `NotificationRequest`；
- `ExtensionContext`（只暴露受控的数据源、时间、日志、状态和 Connector 能力）。

第一阶段已经提供这些契约的 Go 类型和调度兼容 Registry；第二阶段现已让作业健康、GPFS 和 OOM 都使用完整 Provider 运行时。旧评估器仍作为未删除的兼容代码保留，但不再是活动执行路径。

### 阶段 2：消除 scheduler 分发重复（已落地）

- 把任务类型元数据、配置校验和执行器改成 registry；
- 增加通用 `extension_evaluation`；
- GPFS/OOM 旧任务类型不再注册为活动 handler；配置只使用 `extension_evaluation`，历史常量/旧状态表暂留以便诊断和回滚；
- 统一任务依赖、运行记录、超时和日志。

### 阶段 3：统一 Finding/状态/通知（已落地）

- 简单告警使用通用状态策略；
- 复杂告警使用 Provider + 通用状态服务；
- 通知全部进入平台通知/工作流；
- 投递成功、失败、重试、冷却和聚合由平台统一记录。

GPFS/OOM 的迁移结果：`storage_quota_alert_states` 与 `slurm_oom_risk_alert_states` 的缺失状态会在扩展任务首次执行前导入 `extension_states`；迁移使用数据库唯一状态键和 `ON CONFLICT DO NOTHING`，不会覆盖扩展运行时已经产生的状态。迁移完成后，旧执行器没有注册入口，当前任务运行结果只来自 `extension_evaluation`。

### 阶段 4：迁移作业健康（已落地第一版）

作业健康已经按这个顺序完成第一版迁移：保留 `job.health` 和现有 AlertEvent 作为兼容数据源，Finding 成为新的通知权威输入；现有工作流仍保留用于未迁移规则，但会跳过扩展所有权事件。

### 阶段 5：按需增加外部运行时

只有出现以下明确需求才增加外部插件宿主：

- 需要非 Go 运行时；
- 需要独立安装/升级；
- 需要隔离不稳定依赖；
- 需要第三方团队独立交付。

外部运行时的协议必须先由阶段 1 的 Finding/Health/Capability 契约稳定下来，不能先做一个可以任意执行代码的“万能插件”。

## 10. 不建议的方案

1. **每个功能继续新增一个专用 scheduled task。** 这会继续扩大 catalog、normalizer、switch、状态模型和测试矩阵。
2. **做一个只有 `Execute(ctx)` 的万能接口。** 它无法表达依赖、输入输出、权限、版本和数据质量，最后仍会把逻辑藏在实现内部。
3. **让扩展直接操作 GORM/数据库。** 这会把持久化结构变成扩展协议，后续无法替换状态存储和并发控制。
4. **让扩展直接发邮件或自己找邮箱。** 这会重新引入开发环境误发、正式环境邮箱来源不一致和投递状态不一致的问题。
5. **用任意 Shell/SQL/JavaScript 作为插件接口。** 这会扩大权限边界，且无法稳定校验输入输出。
6. **立即把所有现有功能重写成插件。** 当前代码已经有业务数据和兼容页面，应该先抽公共契约，再逐个迁移。
7. **把所有内容塞进 JSONB 而不建立 schema。** 配置型扩展必须有版本、校验、默认值来源、诊断和升级规则，否则只是把硬编码从 Go 移到不可检查的 JSON。

## 11. 后续演进项（不属于第一阶段）

第一阶段已经确定并落地的边界包括：状态使用 `extension_states`，调度配置暂复用 `configs/scheduled-tasks/` 中的 `extension_evaluation`，Provider 采用静态编译注册和受控实现名，管理页通过公共详情外壳承载扩展贡献。以下只保留确实尚未实现、且不阻塞当前平台验收的演进项：

- **显式 Extension Instance**：当前是 single implicit instance；如需同一 Definition 的多份独立配置，按 9.1.2 增加实例身份、实例级 trigger binding 及状态/通知迁移；
- **外部运行时**：如需非 Go 运行时、独立升级或故障隔离，再确定 HTTP/gRPC sidecar 或 host 管理子进程协议；
- **可安装的前端扩展贡献**：当前前端贡献仍随平台静态编译注册，后续再评估可安装页面插件的生命周期和权限边界；
- **多实例调度**：如需多个 worker 或多服务实例并行，再补充调度 claim/lease 的部署策略；当前不改变既有调度和告警链路。

这些演进项不影响当前 GPFS、OOM 和作业健康扩展的运行，也不改变本阶段保持的 legacy State / Notification 活动链路。

## 12. 验收标准

扩展基础设施达到可用标准后，至少应满足：

- 新增一个配置型规则不需要修改 scheduler 主循环、通知通道和状态服务；
- 新增一个复杂 Provider 不需要新增独立邮件发送路径；
- Finding 的身份包含集群和稳定对象 ID，数组作业使用 `array_display_id`；
- 进程重启后状态、冷却、重试和待发送 claim 仍有效；
- 多实例/重复执行下，同一 Finding 不会在冷却窗口内重复投递；
- 查询失败、数据不足、对象已消失和映射缺失不会被当作正常或风险；
- 开发环境和正式环境的收件人规则在公共通知层执行，扩展不能绕过；
- 每个扩展都有配置诊断、健康状态、版本和运行结果；
- 前端至少可以使用通用对象链接和证据展示，不需要为每条 Finding 按字段名增加分支；
- 现有 GPFS、OOM、作业健康功能迁移前后关键场景结果一致。

## 参考资料

[^1]: Prometheus, [Alertmanager](https://prometheus.io/docs/alerting/latest/alertmanager/)，说明告警的去重、分组、路由、静默和抑制。
[^2]: Prometheus, [Alertmanager configuration](https://prometheus.io/docs/alerting/latest/configuration/)，说明 `group_by`、`group_wait`、`group_interval`、`repeat_interval` 和配置校验/重载。
[^3]: OpenTelemetry, [Components](https://opentelemetry.io/docs/collector/components/)，说明 receiver、processor、exporter、connector 和 extension 的角色划分。
[^4]: OpenTelemetry, [Architecture](https://opentelemetry.io/docs/collector/architecture/)，说明由配置构造 Pipeline、组件连接和各 pipeline 的状态隔离。
[^5]: OpenTelemetry, [Build a custom Collector with OpenTelemetry Collector Builder](https://opentelemetry.io/docs/collector/extend/ocb/)，说明使用 manifest 组装定制发行版和组件集合。
[^6]: Grafana, [Plugin types and usage](https://grafana.com/developers/plugin-tools/key-concepts/plugin-types-usage)，说明 app、data source、panel 三类插件及其配置/供应方式。
[^7]: Grafana, [Plugin backend system](https://grafana.com/developers/plugin-tools/key-concepts/backend-plugins)，说明后端插件通过子进程和 RPC/gRPC 运行，并提供查询、资源、健康检查和指标能力。
[^8]: HashiCorp, [go-plugin README](https://raw.githubusercontent.com/hashicorp/go-plugin/main/README.md)，说明 RPC/gRPC、跨语言、协议版本、校验和进程隔离。
[^9]: HashiCorp, [go-plugin internals](https://raw.githubusercontent.com/hashicorp/go-plugin/main/docs/internals.md)，说明 host/plugin 进程、启动握手和协议版本。
