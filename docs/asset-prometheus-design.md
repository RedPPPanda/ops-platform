# 资产模型与 Prometheus 接入设计

## 当前目标

平台侧维护稳定资产模型，Prometheus 作为只读数据源提供动态状态和指标。两者分层：

- 资产主数据：集群、节点、角色、标签、人工说明、业务归属。
- 短期状态：在线状态、Exporter 状态、最近观测时间、指标摘要，优先写入 Redis。
- 时序数据：CPU、内存、磁盘、GPU 等历史曲线继续保留在 Prometheus / Thanos / VictoriaMetrics。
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

当前已实现三层配置：

### data_sources

保存外部只读数据源连接配置。

关键字段：

- `name`
- `type`：当前支持 `prometheus`
- `url`
- `auth_type`
- `username`
- `password` / `token`：接口不回显
- `status`
- `timeout_seconds`
- `config`：连接层扩展参数，不再承载主要解析规则

一个 Prometheus 数据源可以绑定多个集群，适合多集群汇总到一个 Prometheus 的场景。

### metric_profiles

保存 Prometheus / exporter 解析规则和指标模板。

关键字段：

- `data_source_id`
- `scope_type`：`global`、`cluster`、`node`
- `cluster_id`
- `node_id`
- `priority`
- `enabled`
- `config`

配置选择优先级：

1. 节点级指标配置
2. 集群级指标配置
3. 全局指标配置
4. 数据源旧 `config` 兼容配置
5. 平台默认配置

当前 `config` 支持：

```json
{
  "label_mapping": {
    "cluster": "cluster",
    "instance": "instance",
    "role": "role",
    "job": "job"
  },
  "template_type": "system",
  "status": {
    "query": "up",
    "stale_after_seconds": 300,
    "offline_after_seconds": 900,
    "cache_ttl_seconds": 120
  },
  "node_panels": [
    {
      "key": "cpu_usage",
      "title": "CPU 使用率",
      "type": "stat",
      "unit": "%",
      "query": "100 - (avg(rate(node_cpu_seconds_total{cluster=\"$cluster\",instance=\"$instance\",mode=\"idle\"}[5m])) * 100)",
      "ttl_seconds": 60
    }
  ],
  "node_table_columns": [
    {
      "key": "cpu_usage",
      "title": "CPU 使用率",
      "type": "stat",
      "unit": "%",
      "query": "100 - (avg by(instance)(rate(node_cpu_seconds_total{cluster=\"$cluster\",mode=\"idle\"}[5m])) * 100)",
      "ttl_seconds": 60
    }
  ],
  "cluster_panels": [
    {
      "key": "cluster_cpu_usage",
      "title": "CPU 平均使用率",
      "type": "stat",
      "unit": "%",
      "query": "100 - (avg(rate(node_cpu_seconds_total{cluster=\"$cluster\",mode=\"idle\"}[5m])) * 100)",
      "ttl_seconds": 60
    }
  ]
}
```

旧版 `cluster_label`、`instance_label`、`role_label`、`job_label`、`status_query`、`cache_ttl_seconds` 和 `panels` 仍保持兼容，但新配置优先使用上面的结构。

状态字段不是纯手工静态值。平台会读取 Prometheus instant query 的样本时间戳：`up <= 0` 视为 `offline`，样本超过 `stale_after_seconds` 视为 `stale`，超过 `offline_after_seconds` 视为 `offline`。

### Redis 状态缓存

短期状态不频繁写数据库，优先写 Redis：

- `ops:cluster:summary:{cluster_id}`
- `ops:cluster:metrics:{cluster_id}`
- `ops:node:status:{node_id}`
- `ops:node:metrics:{node_id}`

当前已实现：

- 数据源同步状态：按绑定集群查询 Prometheus，并写入集群摘要缓存。
- 数据源发现节点：按 `cluster_id + hostname` 去重，把同一主机的多个 exporter 聚合为一个节点。
- 节点状态缓存：节点发现时同步写入节点状态快照。
- 节点指标缓存：节点详情按 `node_panels` 配置查询 Prometheus，并短期缓存指标面板结果。
- 集群指标缓存：集群详情按 `cluster_panels` 配置查询 Prometheus 聚合指标，并短期缓存运行概览。

Redis 是优化层，不是唯一数据源。读取缓存失败应降级为数据库或 Prometheus 查询；写入缓存失败只影响加速效果，不应让业务接口失败。

Redis 缓存适合做前端可视化观测，但不建议做成可随意编辑的配置源。当前缓存观测页只读展示 `ops:*` 缓存键、用途、TTL、大小和脱敏后的 JSON 预览；接口需要 JWT 和 `system_read_cache` 权限。配置变更仍应落在 MetricProfile、数据源和调度任务中。

平台仪表盘不展示人工登记的 CPU / 内存 / GPU 容量。节点列表和节点详情优先从 Prometheus 获取当前运行状态；`node_table_columns` 用于兼容配置列表列，`node_panels` 用于兼容配置详情页指标面板。这样 GPU 节点、IO 节点、计算节点可以绑定不同 MetricProfile，展示不同指标。

### 监控模板

`MetricTemplate` 是新的可复用展示模板，避免把集群面板、节点面板、节点健康列表列都塞进同一个 `MetricProfile`。新增监控展示应优先通过模板配置扩展，避免在前端页面里硬编码具体指标。

当前已实现：

- 模板表：`metric_templates`
- 绑定表：`metric_template_bindings`
- 后端接口：`/api/v1/metric-templates`
- 前端页面：`/metric-templates`
- 已接入模板类型：`cluster_panel`、`gpu_panel`、`hardware_panel`、`storage_panel`、`job_panel`、`node_health_table`、`node_panel`
- 面板模板统一使用 `config.blocks`，支持 `line_chart` 趋势图和 `table` 列表展示块
- 旧版 `panels/trends` 在导入、保存和启动迁移时会归一化为 `blocks`
- 配置文件模板可放在 `configs/monitoring-templates/{source}.json`，导入时优先读取配置文件，缺失时回退内置模板

节点健康列表读取顺序：

1. 查找启用的 `node_health_table` 模板绑定。
2. 按绑定优先级合并列，列 `key` 去重。
3. 支持绑定范围：`global`、`cluster`、`role`、`node`、`label`。
4. 没有命中新模板时，回退到兼容配置 `MetricProfile.node_table_columns`。

节点健康列表模板配置示例：

```json
{
  "columns": [
    {
      "key": "node_up",
      "title": "在线",
      "type": "status",
      "query": "up{cluster=\"$cluster\"}"
    },
    {
      "key": "load1",
      "title": "Load1",
      "type": "stat",
      "query": "ce_node_load1{cluster=\"$cluster\"}"
    }
  ]
}
```

面板展示块模板示例：

```json
{
  "blocks": [
    {
      "key": "cpu_usage",
      "title": "集群平均 CPU 使用率",
      "type": "line_chart",
      "display_type": "line_chart",
      "unit": "%",
      "query": "avg by (site) (node_ext_node_cpu_usage_ratio{site=\"$cluster\"} * 100)"
    },
    {
      "key": "gpfs_storage_pools",
      "title": "GPFS Storage Pool 容量",
      "type": "table",
      "display_type": "table",
      "row_key": ["filesystem", "pool"],
      "queries": {
        "data_total_bytes": "cluster_ext_gpfs_api_storage_pool_data_total_bytes{site=\"$cluster\"}",
        "data_usage_ratio": "cluster_ext_gpfs_api_storage_pool_data_usage_ratio{site=\"$cluster\"}"
      },
      "columns": [
        { "key": "filesystem", "title": "文件系统", "source": "label", "label": "filesystem" },
        { "key": "pool", "title": "Pool", "source": "label", "label": "pool" },
        { "key": "data_usage_ratio", "title": "Data 使用率", "source": "metric", "metric": "data_usage_ratio", "format": "ratio_percent" },
        { "key": "data_total_bytes", "title": "Data 总量", "source": "metric", "metric": "data_total_bytes", "format": "bytes" }
      ]
    }
  ]
}
```

监控页拆分为：

- 集群监控：按绑定模板的 `blocks` 展示集群级趋势、GPFS 表格、硬件和作业等内容。
- 节点健康：以分页列表展示节点状态，动态指标列优先复用 `node_health_table` 模板。页面只保留主机名、状态、观测时间等最小基础字段，CPU、Load、GPU、IO、文件系统等健康指标必须通过模板列配置。

`MetricProfile.config.template_type` 用于模板分类，当前建议值包括 `system`、`node_table`、`gpu`、`hardware`、`storage`、`job`、`user` 和 `custom`。

注意 `node_table_columns` 的 PromQL 应返回多个带 `instance` 标签的样本，平台会按 `instance` 去掉端口后的 hostname 回填到节点。例如 `ce_node_load1` 来自 ce_node_exporter 的 `:9199`，适合配置为：

```json
{
  "key": "load1",
  "title": "Load1",
  "type": "stat",
  "unit": "",
  "query": "ce_node_load1{cluster=\"$cluster\"}"
}
```

### 后续同步任务

当前同步为手动触发接口：

- `POST /api/v1/datasources/:id/sync-status`
- `POST /api/v1/datasources/:id/discover-nodes`

后续建议增加 `metric_sync_jobs` 或调度任务，保存：

- 数据源
- 指标配置
- 目标范围
- 同步间隔
- 最近成功时间
- 最近错误
- 状态

## Prometheus 指标映射

当前已支持 `up` 作为状态和节点发现入口，并支持用 `panels` 配置节点详情指标摘要。常见 exporter 指标建议按环境配置为模板：

- 在线状态：`up{job="node"}`
- 主机信息：`node_uname_info`
- CPU：`node_cpu_seconds_total`
- 内存：`node_memory_MemAvailable_bytes` / `node_memory_MemTotal_bytes`
- 磁盘：`node_filesystem_avail_bytes` / `node_filesystem_size_bytes`
- Load：`node_load1`
- GPU：根据 `nvidia-smi` / DCGM exporter 实际指标配置
- ce_node_exporter：通过指标配置自定义 PromQL 和标签映射

映射原则：

- Prometheus 的 `instance` 不一定等于平台 `hostname`，需要支持映射规则。
- 发现节点时默认从 `instance` 去掉端口得到 hostname。
- 同一 hostname 的多个 exporter 聚合为一个节点。
- exporter 来源写入节点 `metadata.exporters`、`metadata.jobs`、`metadata.instances`。
- 节点指标查询支持 `$cluster`、`$hostname`、`$node`、`$instance` 变量；`$instance` 优先选择 node_exporter 常用的 `:9100` 实例。
- 后续可增加“待确认节点”流程，避免自动导入不符合规则的目标。

## 时序查询

平台新增通用 Prometheus `query_range` 查询能力，用于趋势图和容量分析：

- 接口：`GET /api/v1/monitoring/query-range`
- 权限：JWT + `system_read_overview`
- 参数：
  - `cluster_id`：优先使用集群绑定的 MetricProfile 查找 Prometheus 数据源
  - `node_id`：优先使用节点绑定的 MetricProfile 查找 Prometheus 数据源，并注入 `$hostname`、`$node`、`$instance`
  - `data_source_id`：也可直接指定 Prometheus 数据源
  - `query`：PromQL，支持 `$cluster`、`$cluster_code` 等变量
  - `start` / `end`：RFC3339 时间
  - `step`：采样间隔，例如 `1m`、`5m`、`15m`
  - `unit`：用于结果归一化，例如 `%` 会把负值修正为 0

监控页当前第一版使用该接口展示：

- CPU 使用率
- 内存使用率
- 平均 Load1
- 网络接收速率
- 网络发送速率

监控页支持两个观察层级：

- 集群趋势：用于容量、整体负载和网络吞吐观察。
- 节点趋势：用于单节点排障，节点选择器按当前集群加载节点，查询变量复用节点详情的 instance 映射。

后续 GPU、硬件、GPFS、Slurm 作业趋势图都应复用这个接口，不再为每类指标单独写查询接口。

## 用户监控 textfile 采集

用户登录、长期未登录、账号锁定和僵尸进程不适合由平台主动登录节点获取。推荐在登录节点通过 `node_exporter` textfile collector 暴露只读指标：

```text
hpc_user_login_session_active{cluster="hanhai20",node="login01",user="alice"} 1
hpc_user_last_login_timestamp_seconds{cluster="hanhai20",user="alice"} 1716000000
hpc_user_zombie_processes{cluster="hanhai20",node="login01",user="alice"} 0
hpc_user_account_locked{cluster="hanhai20",user="alice"} 0
```

脚本规范：

- 定时周期建议 5 到 15 分钟。
- 避免暴露命令行、PID 等高基数字段。
- 写入临时文件后原子替换最终 `.prom` 文件。
- 平台只从 Prometheus 查询，不直接登录登录节点或管理节点。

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

### 已完成

1. 集群与节点资产模型。
2. 数据源配置和 Prometheus 连通性检查。
3. 指标配置拆分，支持全局/集群/节点范围绑定。
4. Prometheus `up` 查询同步集群状态摘要到 Redis。
5. Prometheus 节点发现导入，按 hostname 去重并聚合 exporter。
6. 资产列表分页、筛选、排序。
7. 集群详情和节点详情读取状态缓存。
8. 节点详情读取 MetricProfile 指标面板并展示当前摘要。
9. 集群详情读取 MetricProfile 指标面板并展示运行概览。
10. Redis 缓存观测页。
11. 节点列表显示模板 `node_table_columns`。

### 下一步

1. 把 GPU、磁盘、文件系统等指标补成 MetricProfile 中的模板配置。
2. 实现指标配置的测试查询/预览。
3. 集群详情展示异常节点 Top N 和 exporter 异常。
4. 增加周期性同步任务。
5. 增加导入预览/待确认节点，降低误导入风险。
