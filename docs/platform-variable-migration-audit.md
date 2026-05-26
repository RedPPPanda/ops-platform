# 平台变量迁移审查

## 结论

本次不采用“自动检测候选变量”的机制。平台变量改为显式维护的内置变量目录：

- 配置文件：`configs/platform-variables/defaults.json`
- 启动种子：`seedDefaultPlatformVariables`
- 行为：只创建数据库中不存在的变量，不覆盖已存在变量，保证前端可编辑配置不被重置。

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

仍存在：

- 默认 columns
- 默认 query kind 列表
- 默认 tooltip 变量
- 默认 derived_fields
- 前端字段标题和格式化兜底

下一步应改为：后端提供作业监控字段元数据，前端读取元数据展示，避免前后端各维护一份默认字段。

### 节点健康前端默认列

位置：

- `frontend/src/views/NodeHealthTemplates.vue`

仍存在：

- 旧 exporter 默认列
- 旧 IPMI/NVIDIA query

下一步应改为：节点健康配置页的“默认列”来自平台变量目录或后端元数据，不在前端硬编码。

### 监控模板默认 blocks

位置：

- `backend/internal/api/metric_templates.go`
- `configs/monitoring-templates/unified_exporter.json`

处理原则：

- 页面展示 blocks 继续放监控模板。
- 具有复用价值的指标同步维护为平台变量。
- GPFS/GPU/IPMI/节点状态等变量优先在 `defaults.json` 中维护。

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

1. 将作业监控页面的默认字段、派生字段、tooltip 模板改为读取平台变量或后端元数据。
2. 将节点健康配置页的默认列改为读取平台变量或后端元数据。
3. 梳理监控模板 blocks 与平台变量的引用关系，减少同一指标在模板和变量中重复定义。
4. 扩展变量告警的 `group_by` 和多条件组合能力。
5. 最后清理后端作业监控默认 query/derived_fields 的重复定义，只保留必要兜底。
