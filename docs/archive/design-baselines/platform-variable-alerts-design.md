# 平台变量与告警体系设计

> 文档状态：历史设计基线。现行产品语义使用“平台参数”，实际告警能力以当前配置和实现为准。

## 目标

现有告警以 PromQL 为中心，适合 CPU、内存、温度、磁盘等原始指标阈值判断，但不适合平台已经加工出的状态，例如作业健康、节点健康、模板派生字段、表格监控结果、缓存结果等。

新的目标是增加一层“平台变量”：

- 平台内已经查询、计算、配置出的数据都可以注册成变量。
- 变量带统一维度，能够在告警、看板、作业分析、节点分析、报表和自动化动作中复用。
- 告警规则可以引用变量，并支持持续时间判断，例如“作业健康持续疑似限制超过 30 分钟”。
- PromQL 告警继续保留，作为原始指标告警能力。

## 分层

### 数据源层

数据源层只负责获取原始或半加工数据，第一阶段支持：

- `promql`: Prometheus 查询结果。
- `job_monitoring`: 作业监控接口产出的字段和派生字段。
- `node_health`: 节点健康配置产出的字段。
- `monitoring_table`: 监控模板中的表格 block。

后续可以继续增加：

- `asset`: 集群、节点、用户等资产信息。
- `gpfs`: GPFS API 或 exporter 结果。
- `redfish`: BMC/Redfish 结果。
- `cache`: Redis 中已经预热的监控结果。

### 变量层

变量是平台内部的统一数据单元。每个变量包含：

- `key`: 稳定唯一标识，例如 `job.health`、`node.health.cpu_usage`。
- `name`: 展示名称。
- `source_type`: 来源类型。
- `value_type`: `number`、`string`、`bool`、`enum`、`table`。
- `scope_type`: `global`、`cluster`、`node`、`job`、`user`、`filesystem` 等。
- `dimensions`: 变量天然携带的维度定义。
- `config`: 来源配置，例如 PromQL、模板字段、过滤条件、派生字段 key。
- `refresh_seconds`: 采样周期。
- `retention_seconds`: 样本保留时间。
- `enabled`: 是否启用。

### 关系层

变量样本必须带维度，避免变成孤立值。第一阶段统一使用：

- `cluster_id`
- `node_id`
- `subject_type`
- `subject_key`
- `labels`

示例：

- 作业变量：`subject_type=job`，`subject_key=935944`，labels 包含 `user`、`partition`、`state`、`nodes`。
- 节点变量：`subject_type=node`，`subject_key=cnode01`，labels 包含 `role`、`hostname`。
- 文件系统变量：`subject_type=filesystem`，`subject_key=gpfs`，labels 包含 `pool`、`disk`。

这样后续可以在规则中按维度关联：

- 作业申请核数与实际 CPU 使用核数。
- 作业运行节点与节点健康。
- 用户与其作业、节点资源消耗。

### 规则层

告警规则分两类：

- `promql`: 现有 PromQL 阈值规则。
- `variable`: 平台变量规则。

变量规则第一阶段采用结构化条件，不直接引入复杂表达式语言：

- 选择变量。
- 配置过滤条件。
- 配置操作符：`==`、`!=`、`>`、`>=`、`<`、`<=`、`contains`、`regex`。
- 配置阈值或目标值。
- 配置持续时间 `for_seconds`。
- 配置分组维度，例如 `job_id`、`user`、`node`、`cluster`。

示例：

```json
{
  "variable_key": "job.health",
  "operator": "==",
  "value": "limited",
  "for_seconds": 1800,
  "group_by": ["cluster_id", "subject_key", "user"]
}
```

## 存储策略

短期不新增独立时序数据库。

- Prometheus 继续存原始指标时序。
- Redis 存查询缓存和预热结果。
- PostgreSQL 存变量定义、变量样本、告警规则状态、告警事件。

原因：

- 平台变量是加工后的状态和业务语义，频率低于原始指标。
- 第一阶段数据量可控，PostgreSQL 足够。
- 后续如果变量样本量明显增长，可以将样本表迁移到 PostgreSQL 分区表或 TimescaleDB。

## 已新增后端模型

### `platform_variables`

保存变量定义。

核心字段：

- `key`
- `source_type`
- `value_type`
- `scope_type`
- `data_source_id`
- `metric_template_id`
- `dimensions`
- `config`
- `refresh_seconds`
- `retention_seconds`

### `platform_variable_samples`

保存变量采样值。

核心字段：

- `variable_id`
- `cluster_id`
- `node_id`
- `subject_type`
- `subject_key`
- `labels`
- `value_number`
- `value_string`
- `value_bool`
- `observed_at`
- `expires_at`

### `alert_rule_states`

保存持续型规则状态。

核心字段：

- `alert_rule_id`
- `variable_id`
- `fingerprint`
- `condition_met`
- `pending_since`
- `first_matched_at`
- `last_matched_at`
- `last_evaluated_at`
- `fired_at`
- `resolved_at`

该表用于判断“持续超过 N 分钟”，避免每次评估只看瞬时值。

## 第一阶段实现状态

已完成：

1. 后端数据模型和文档。
2. 变量定义 API：列表、新建、编辑、删除、预览。
3. 变量样本 API：支持按变量读取历史样本和最新样本。
4. 变量采样服务：
   - 支持 `job_monitoring` 和 `node_health`。
   - 样本写入 `platform_variable_samples`。
   - 过期数据按 `retention_seconds` 清理。
5. 调度任务新增 `platform_variable_sampling`。
6. 告警规则支持 `rule_type=promql` 和 `rule_type=variable`。
7. 变量告警支持 `for_seconds`，通过 `alert_rule_states` 判断持续时间。
8. 告警事件继续写入 `alert_events`，并补充 `value_text` 存储字符串、枚举、布尔变量值。
9. 前端已新增“平台变量”页面，并改造“告警规则”页面支持变量规则配置。

仍需继续收口：

1. 作业监控页面的默认字段、派生字段、悬浮提示模板继续从平台变量或后端元数据读取。
2. 节点健康配置页的默认列继续从平台变量目录或后端元数据读取。
3. 监控模板 blocks 与平台变量之间建立更明确的引用关系，避免展示字段和复用变量重复维护。

## 第一批推荐内置变量

- `job.health`: 作业健康状态。
- `job.cpu_usage_percent`: 作业 CPU 利用率。
- `job.allocated_cpu`: 作业申请核数。
- `job.gpu_usage_percent`: 作业 GPU 利用率。
- `job.allocated_gpu`: 作业申请 GPU 数。
- `node.health.status`: 节点健康状态。
- `node.cpu_usage`: 节点 CPU 使用率。
- `node.memory_usage`: 节点内存使用率。
- `node.ipmi_power`: 节点整机功耗。
- `node.ipmi_outlet_temperature`: 节点出风温度。

## 关键约束

- 不把某个集群的特殊字段写死到告警逻辑里。
- 变量来源必须通过配置描述，后续可以由模板、字段、PromQL 或 API 适配器生成。
- 变量样本必须带维度和 labels，便于跨模块关联。
- 告警事件继续复用现有 `alert_events`，避免用户侧出现两套告警入口。
