# 平台变量迁移审查

## 结论

本次不采用“自动检测候选变量”的机制。平台变量改为显式维护的配置变量目录：

- 配置文件：`configs/platform-variables/variable-patches.json`
- 工作方式说明：`docs/platform-variables.md`
- 启动归一化：`normalizePlatformVariableConfigs`
- 行为：缺失变量会按配置创建；已存在变量只补齐缺失配置、名称、单位、维度和刷新参数。管理元数据由配置文件控制，包括 `managed_by`、`category`、`visibility`、`editable`、`lock_fields`。

这样可以避免自动检测漏掉字段，也避免每次启动把用户改过的变量覆盖回默认值。

## 已迁入平台变量目录

### 作业监控

来源：`job_monitoring`

已迁入：

- `job.health`
- `job.health_message`
- `job.cpu_usage_cores`
- `job.allocated_cpu_cores`
- `job.cpu_usage_percent`
- `job.memory_bytes`
- `job.allocated_memory_bytes`
- `job.read_bps`
- `job.write_bps`
- `job.processes`
- `job.allocated_gpu_count`
- `job.gpu_usage_percent`
- `job.gpu_memory_bytes`
- `job.gpu_processes`
- `job.elapsed_seconds`
- `job.queue_seconds`

这些变量覆盖了作业监控页面中最核心的健康、资源申请、实际使用、GPU、IO、时间字段。

### 节点健康

来源：`node_health`

已迁入：

- `node.health.status`
- `node.cpu_usage_percent`
- `node.memory_usage_percent`
- `node.load1`
- `node.network_receive_bps`
- `node.network_transmit_bps`
- `node.gpu_usage_percent`
- `node.gpu_temperature_celsius`
- `node.ipmi_power_watts`
- `node.ipmi_outlet_temperature_celsius`
- `node.ipmi_cpu_temperature_celsius`
- `node.local_disk_read_iops`
- `node.local_disk_write_iops`

这些变量对应节点健康列表里的动态列配置，后续可以用于节点异常持续告警、节点资源分析和报表。

### GPFS

来源：`promql`

已迁入：

- `gpfs.cluster.read_bps`
- `gpfs.cluster.write_bps`
- `gpfs.storage_pool.data_usage_percent`
- `gpfs.storage_pool.metadata_usage_percent`
- `gpfs.pdisk.status`

这部分优先覆盖集群吞吐、Storage Pool 使用率和物理盘状态。后续如果 exporter 指标稳定，可以继续补齐延迟、IOPS、节点级 GPFS 指标。

### GPU

来源：`promql`

已迁入：

- `gpu.cluster.usage_percent`
- `gpu.device.temperature_celsius`

这部分覆盖集群平均 GPU 利用率和设备级 GPU 温度。作业级 GPU 使用已通过 `job.gpu_*` 变量覆盖。

## 当前规则化方向

### Prometheus 样本提取规则

位置：

- `backend/internal/api/platform_variables.go`
- `frontend/src/views/PlatformVariables.vue`

已完成：

- `source_type=promql` 的平台变量支持 `config.extract_rule`，用同一套规则把 Prometheus 的 `labels/value/timestamp` 转成平台变量样本。
- `extract_rule.subject_type` / `subject_key` 定义对象类型和对象主键，例如 job、node、cluster、storage_pool；`node_key` 可把样本关联到资产节点。
- `extract_rule.labels` 定义标准化标签映射，支持 `{{labels.xxx}}`、`{{labels.instance|hostname}}`、`{{labels.job_id|or:jobid}}` 这类模板。
- `extract_rule.value` 定义变量值来源，默认使用 `{{value}}`。
- `extract_rule.filters` 支持基础样本过滤。
- 平台变量页面新增 PromQL 规则辅助入口，可一键生成集群、节点、作业三类基础提取规则。
- 内置监控 block 变量默认写入 `extract_rule`，后续后台采样、预览和页面引用会走同一套提取规则。

仍需继续收口：

- 更多复杂字符串函数和 lookup 映射可以继续扩展到模板 pipe 中。

### 平台变量转换规则

位置：

- `backend/internal/api/platform_variables.go`
- `backend/internal/jobs/scheduler.go`
- `frontend/src/views/PlatformVariables.vue`

已完成：

- 新增 `source_type=transform`，支持读取已有平台变量样本并生成新的平台变量样本。
- `config.inputs` 声明输入变量，包含 `key`、`alias`、`required`，规则表达式使用 alias 引用输入值。
- `config.inputs[].aggregate` 支持 `last`、`first`、`sum`、`avg`、`min`、`max`、`count`，用于把同一分组内多条输入样本归并成一个 alias 值。
- `config.transform_rule.group_by` 支持按 `cluster_id`、`node_id`、`subject_type`、`subject_key`、`label.xxx` 分组。
- `config.transform_rule.value` 支持基础算术表达式，例如 `cpu / allocated_cpu * 100`，并支持 `sum()`、`avg()`、`min()`、`max()`、`count()`、`fallback()`。
- `config.transform_rule.filters` 支持条件过滤，例如 `allocated_cpu > 0`。
- `config.transform_rule.rules` 支持条件输出，适合生成健康状态、等级、文本说明等枚举/字符串变量。
- `config.transform_rule.rules[].lookup` 支持枚举映射，例如把状态码映射为 `ok/error/unknown`。
- `config.transform_rule.status_rules` 支持按条件设置样本状态。
- `config.transform_rule.labels` 支持为输出样本补充标准化标签。
- 后台采样任务会先写入原始变量样本，再采样 transform 变量，避免转换变量读不到本轮输入样本。
- 作业监控聚合规则优先读取 `job_aggregation` 平台变量，接口不再内置旧聚合规则兜底。
- 作业派生字段优先读取平台变量配置，`job.cpu_usage_percent` 已迁为 `expression: cpu / allocated_cpu * 100`，健康状态和健康说明在该表达式之后执行。
- 作业监控 GPU UUID 到序号、GPU 利用率的辅助查询已迁为 `job_support_query` 平台变量。
- 作业监控 TOP CPU/内存/IO/GPU 列表已迁为 `job_top` 平台变量，可配置响应位置、排序字段、数量和是否过滤 0 值。

仍需继续收口：

- 作业监控页面仍在实时组装 Job 对象，后续应改为优先读取平台变量样本。
- 作业监控页面仍保留 Job 对象组装器；下一步应继续把 Job 字段落样、缓存和告警读取统一到平台变量样本。

## 保留在监控模板中的内容

以下内容暂时保留在监控模板中，不直接迁成变量：

- 趋势图展示结构：`line_chart`
- 表格展示结构：`table`
- 表格列宽、分页、排序等 UI 展示配置
- 监控页面分组：集群监控、性能监控、加速卡监控、硬件监控、存储和文件系统监控
- 图表专用 query，例如只服务于展示趋势、不需要被告警或分析复用的 query

原因：平台变量表达“可复用语义字段”，监控模板表达“页面如何展示”。两者需要关联，但不应完全合并。

## 仍需继续迁移的硬编码

### 作业监控默认配置

位置：

- `backend/internal/api/job_monitoring.go`
- `frontend/src/views/JobMonitoringTemplates.vue`
- `frontend/src/views/Jobs.vue`

已迁移：

- 作业监控展示字段默认来源改为 `source_type=job_monitoring` 且 `config.display_section=job_table` 的平台变量。
- 作业监控字段名称、展示顺序、tooltip 模板、tooltip 变量、formatter 等元数据由平台变量配置提供。
- 作业健康和健康说明的默认派生规则迁入平台变量配置，后端默认派生字段优先读取平台变量。
- 作业监控查询项默认来源改为 `source_type=job_monitoring` 且 `config.display_section=job_query` 的平台变量。
- 作业监控配置页的查询配置改为选择平台变量，模板中只保存 `variable_key` 和启用状态。
- 作业监控聚合规则默认来源改为 `source_type=job_monitoring` 且 `config.display_section=job_aggregation` 的平台变量。
- 作业监控配置页新增“聚合规则”，模板中优先保存聚合规则 `variable_key`，具体 actions 由平台变量维护。
- 平台变量预览链路现在会展示“查询变量 -> 聚合规则 -> 派生/展示字段”，查询变量和聚合规则不再只显示一个固定字段模板。
- 后端启动归一化和统一 exporter 模板导入会把旧 `job_monitoring.queries` 中能匹配到的 PromQL 自动补齐 `variable_key`，并清理 query/title/description。

仍需继续收口：

- 作业监控页面本身仍有少量字段格式化兜底，后续应统一复用平台变量 formatter。

### 节点健康前端默认列

位置：

- `frontend/src/views/NodeHealthTemplates.vue`

已迁移：

- 节点健康配置页默认列来源改为 `source_type=node_health` 且 `config.display_section=node_health` 的平台变量。
- 节点健康列可以直接选择平台变量，保存 `variable_key`。
- 后端节点健康表格列支持通过 `variable_key` 解析平台变量，并由变量带出 key、名称、单位、PromQL、类型和缓存时间。

仍需继续收口：

- 旧配置中已经保存的纯 PromQL 列仍可读取。后续可以增加一次性迁移，把已有节点健康模板列补上对应 `variable_key`，再移除纯 PromQL 列编辑入口。

### 监控模板默认 blocks

位置：

- `backend/internal/api/metric_templates.go`
- `configs/monitoring-templates/unified_exporter.json`
- `frontend/src/views/MetricTemplates.vue`

已迁移：

- 监控模板 blocks 支持保存 `variable_key`。
- 后端监控面板运行态和诊断态会优先通过 `variable_key` 解析平台变量，带出 key、名称、单位、PromQL、节点级 PromQL、缓存 TTL 和展示元数据。
- 前端监控模板编辑页支持为 block 选择平台变量；选择变量后查询语句由变量接管，避免同一指标在模板里重复维护 PromQL。
- 集群监控、加速卡监控、硬件监控、存储和文件系统监控、作业调度监控、用户监控的配置模板优先引用平台变量。
- 已补齐集群 CPU、内存、负载、网络、GPU、IPMI/硬件、GPFS、Slurm 申请量、Job 资源消耗、用户监控等 block 所需的配置提供的平台变量。
- 新 exporter 的节点健康列表默认列已迁到 `node_ext.*` 平台变量，模板列只保留 `variable_key`、key 和展示类型。
- 平台变量预览页会展示变量获取逻辑和常用 config 字段说明，避免 `field`、`display_section`、`formatter` 这类字段含义不清。
- 平台变量配置补丁统一从 `configs/platform-variables/variable-patches.json` 加载，作业监控、节点健康、监控 block、数据源发现、调度器状态规则、GPFS Storage Pool/物理盘表格查询变量已从 Go 硬编码迁出。
- 启动归一化平台变量时只在配置确实缺失或变化时写库，避免每次启动重复更新已有变量。
- 平台变量新增管理元数据：`managed_by` 区分配置提供、用户自定义和系统保留，`category` 用于作业/节点/集群/存储等分类展示，`visibility` 区分普通和高级变量，`editable` 控制是否允许修改和删除，`lock_fields` 控制可编辑变量中仍需锁定的字段。
- 平台变量页面支持按分类、维护方式、编辑性筛选；只读变量仅开放预览，编辑和删除按钮禁用。
- 调度任务默认项迁出到 `configs/scheduled-tasks/defaults.json`，后端启动时只按该配置创建缺失任务；前端新建任务不再写入硬编码默认 JSON。
- 作业监控运行态去掉了代码里的固定列、固定汇总和固定 Slurm 状态兜底；列、汇总、查询、聚合和有效状态需要来自平台变量或监控模板配置。
- 作业监控配置页去掉固定列名、固定 tooltip、固定派生字段规则兜底；恢复默认时只从平台变量中重新装配列、查询、聚合和派生字段。

保留在监控模板中的内容：

- 页面分组和 block 排列。
- 图表、表格、分页、排序等展示结构。
- 表格列结构和展示模式配置。
- 表格 block 的行键、列顺序、分页和格式仍属于展示结构；具体查询应优先引用 `monitoring_table_query` 平台变量。

仍需继续收口：

- 后端启动归一化会把已存在数据库里的纯 PromQL block 按 `block_key` 或 PromQL 匹配并补齐 `variable_key`，匹配成功后清理模板内重复维护的 query、node_query、title、unit。
- 节点详情仍有一批节点级 instant/stat 查询需要继续补成平台变量，尤其是单节点详情里的 pressure、网络错误、TCP 重传、磁盘繁忙、采集器失败数等字段。
- 下一步应继续收口使用侧逻辑：作业监控、节点健康、监控 block 的运行时读取应尽量只依赖平台变量和模板引用，避免在接口或前端重复维护字段解释、排序和格式化规则。当前作业监控的 top 排名、排序字段映射、健康标签文案仍是后续重点。

### 告警规则

位置：

- `backend/internal/api/alert_rules.go`
- `frontend/src/views/AlertRules.vue`

已迁移：

- 告警规则支持 `rule_type=promql` 和 `rule_type=variable`。
- PromQL 规则继续使用数据源和 PromQL 查询。
- 变量规则引用 `platform_variables.variable_id`，不再需要数据源和 PromQL。
- 变量规则支持数字、字符串、枚举、布尔判断。
- 变量规则支持 `for_seconds`，状态写入 `alert_rule_states`。
- 告警事件复用 `alert_events`，变量文本值写入 `value_text`。
- 前端告警规则页面支持选择规则类型、平台变量、匹配值、持续时间、分组配置。

仍需继续完善：

- 变量规则的 `group_by` 当前作为配置字段保存，评估侧下一步需要按分组配置生成更细的 fingerprint。
- 变量规则条件当前是一条结构化条件，后续可扩展为多条件组合。
- 告警规则页面可以继续补变量样本预览，便于创建规则时确认实际值。

## 后续迁移顺序

1. 把已有节点健康模板中的纯 PromQL 列自动匹配并补齐 `variable_key`。
2. 把已有监控模板中的纯 PromQL block 自动匹配并补齐 `variable_key`。
3. 将作业监控底层 `kind` 合并处理器继续拆成可配置 source adapter 元数据。
4. 扩展变量告警的 `group_by` 和多条件组合能力。
5. 继续清理作业监控剩余的排序、top 排名、健康标签等展示元数据兜底。
