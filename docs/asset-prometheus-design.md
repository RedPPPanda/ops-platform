# 资产模型与 Prometheus 接入设计

## 目标

平台侧先维护稳定资产模型，Prometheus 作为只读数据源提供动态状态和指标。两者分层：

- 资产主数据：集群、节点、角色、标签、人工说明、业务归属。
- 观测数据：在线状态、CPU、内存、磁盘、Exporter 状态、采集时间。
- 分析结果：异常摘要、健康评分、风险节点、趋势和聚合统计。

这样 Prometheus、Slurm、GPFS、Kubernetes 等都可以作为数据源接入，不会改变平台资产主模型。

## 当前平台模型

### clusters

集群是平台侧的管理边界，不等于 Prometheus 本身。

关键字段：

- `code`：稳定唯一编码，后续用于数据源、同步任务和规则关联。
- `type`：集群形态，例如 `hpc`、`k8s`、`private_cloud`。
- `environment`：环境，例如 `prod`、`test`、`dev`。
- `data_source_type`：默认 `manual`，后续可设为 `prometheus`。
- `labels`：人工标签，例如地点、部门、资源池。
- `metadata`：扩展元数据，给同步器或插件保存非标准信息。

### nodes

节点是平台侧资产主数据。

关键字段：

- `cluster_id`：节点归属。
- `hostname`：建议与 Prometheus 中的主机标识可关联。
- `management_ip` / `service_ip`：资产识别字段，不代表平台会执行 SSH 命令。
- `role`：节点用途，例如 `login`、`compute`、`storage`、`gpu`。
- `status`：平台侧状态字段，未来可由同步器更新为 `online`、`offline`、`unknown`、`maintenance`。
- `labels`：人工或同步标签，例如机架、队列、分区。
- `metadata`：扩展元数据，例如 Prometheus instance、Exporter job 名称。

## Prometheus 接入层

后续建议新增表：

### metric_datasources

保存数据源配置。

建议字段：

- `name`
- `type`：第一版为 `prometheus`
- `base_url`
- `cluster_code`
- `auth_type`
- `status`
- `sync_interval_seconds`
- `metadata`

### metric_sync_jobs

保存同步任务状态。

建议字段：

- `datasource_id`
- `target`：`nodes`、`node_status`、`node_metrics`
- `last_success_at`
- `last_error`
- `status`

### node_metric_snapshots

保存节点最新状态快照，不直接覆盖资产主数据。

建议字段：

- `cluster_id`
- `node_id`
- `observed_at`
- `online`
- `cpu_usage_percent`
- `memory_usage_percent`
- `disk_usage_percent`
- `load1`
- `exporter_up`
- `raw`

第一版只保留最新快照即可；历史趋势可以后续继续查 Prometheus 或写入时序存储。

## Prometheus 指标映射

第一版建议先支持常见 node_exporter 指标：

- 在线状态：`up{job="node"}`
- 主机信息：`node_uname_info`
- CPU：`node_cpu_seconds_total`
- 内存：`node_memory_MemAvailable_bytes` / `node_memory_MemTotal_bytes`
- 磁盘：`node_filesystem_avail_bytes` / `node_filesystem_size_bytes`
- Load：`node_load1`

映射原则：

- Prometheus 的 `instance` 不一定等于平台 `hostname`，需要支持映射规则。
- 优先通过 `hostname`、`management_ip`、`metadata.prometheus_instance` 关联。
- 不能关联的目标进入“待确认节点”，不直接污染正式资产。

## 查询与分析设计

1000 节点规模不要默认全量展示。建议接口分层：

### 概览接口

例如：

- 总节点数
- 在线节点数
- 离线节点数
- 高 CPU 节点数
- 高内存节点数
- 磁盘风险节点数
- Exporter 异常节点数
- 最近异常 Top N

### 列表接口

默认分页，支持筛选：

- 集群
- 状态
- 节点角色
- 标签
- 异常类型
- 关键词

### 分析接口

第一版先做规则分析：

- 离线节点
- Exporter 异常
- CPU 长时间高水位
- 内存长期高水位
- 磁盘容量风险
- 同一角色/机架/分区集中异常

AI 分析可以后置，先把可解释的规则、阈值、聚合结果做好。

## 开发顺序建议

1. 完善资产模型说明和 UI。
2. 新增 Prometheus 数据源配置表和只读测试连接接口。
3. 实现 Prometheus 查询客户端。
4. 实现节点发现预览，不自动落库。
5. 实现手动确认/匹配后写入节点资产。
6. 实现节点最新状态快照同步。
7. 实现健康概览和异常 Top N。
