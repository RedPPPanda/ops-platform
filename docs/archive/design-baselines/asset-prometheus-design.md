# 资产模型与 Prometheus 接入设计

> 文档状态：历史设计基线。本文保留旧的页面直查 Prometheus 方案，用于迁移对照，不代表当前读模型。

> 2026-09 更新：本文以下内容记录原有“页面可直接查询 Prometheus”的基线。新的用户请求链路以 PostgreSQL 读模型为目标，迁移原则和发布门槛见[数据采集与数据库读模型改造](../../migrations/database-read-model-migration-2026-09.md)。Prometheus 仍是采集源，但不再作为普通页面缓存未命中时的同步回退。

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

当前 `MetricProfile.config` 仍用于数据源解析、状态查询和少量资产详情摘要。新增监控展示不要再放到这里，应进入 `MetricTemplate`：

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
  "auto_refresh_seconds": 60
}
```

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
- 节点指标缓存：节点详情优先按 `node_panel.blocks` 模板查询 Prometheus，并短期缓存指标面板结果。
- 集群指标缓存：集群详情当前仍按数据源状态摘要配置缓存，后续会迁移到监控模板。

Redis 是优化层，不是唯一数据源。读取缓存失败应降级为数据库或 Prometheus 查询；写入缓存失败只影响加速效果，不应让业务接口失败。

Redis 缓存适合做前端可视化观测，但不建议做成可随意编辑的配置源。当前缓存观测页只读展示 `ops:*` 缓存键、用途、TTL、大小和脱敏后的 JSON 预览；接口需要 JWT 和 `system_read_cache` 权限。展示配置变更应落在监控模板，数据源状态和调度参数仍落在数据源与调度任务中。

平台仪表盘不展示人工登记的 CPU / 内存 / GPU 容量。节点列表和节点详情优先从 Prometheus 获取当前运行状态；节点健康列由 `node_health_table.columns` 控制，节点详情摘要由 `node_panel.blocks` 控制。这样 GPU 节点、IO 节点、计算节点可以绑定不同模板，展示不同指标。

### 监控模板

`MetricTemplate` 是新的可复用展示模板，避免把集群面板、节点面板、节点健康列表列都塞进同一个 `MetricProfile`。新增监控展示应优先通过模板配置扩展，避免在前端页面里硬编码具体指标。

当前已实现：

- 模板表：`metric_templates`
- 绑定表：`metric_template_bindings`
- 后端接口：`/api/v1/metric-templates`
- 前端页面：`/metric-templates`
- 已接入模板类型：`cluster_panel`、`gpu_panel`、`hardware_panel`、`storage_panel`、`job_panel`、`node_health_table`、`node_panel`
- 面板模板统一使用 `config.blocks`，支持 `line_chart` 趋势图和 `table` 列表展示块
- 历史库中的旧 `panels/trends` 仅通过启动迁移一次性转为 `blocks`，运行时只维护新格式
- 配置文件模板可放在 `configs/monitoring-templates/{source}.json`，导入时优先读取配置文件，缺失时回退内置模板
- 模板编辑页支持 blocks 可视化维护，同时保留 JSON 高级编辑

节点健康列表读取顺序：

1. 查找启用的 `node_health_table` 模板绑定。
2. 按绑定优先级合并列，列 `key` 去重。
3. 支持绑定范围：`global`、`cluster`、`role`、`node`、`label`。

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

表格块使用 Prometheus instant query，后端按数据源、范围、PromQL 和单位写入 `ops:monitoring:instant:*` 缓存；配置了自动刷新时，缓存接近过期会提前后台刷新。前端对表格块按块串行、块内限制并发查询，避免 GPFS 物理盘等大表在自动刷新时一次性打满浏览器和 Prometheus。

监控查询块支持缓存策略字段：

- `cache_enabled`: 是否写入 Redis，默认开启。
- `cache_mode`: `prefer_cache` 表示页面优先读取 Redis；缓存缺失或过期时立即返回并后台预热，避免页面等待 Prometheus。
- `cache_ttl_seconds`: 数据新鲜期。超过该时间会标记为 `cache_stale` 并触发后台刷新。
- `stale_ttl_seconds`: Redis 保留旧值的时间。旧值可用于刷新期间继续展示上一次结果。

平台管理端在主布局内使用前端 `keep-alive` 缓存页面实例。用户在菜单间切换后返回原页面时，页面保留已加载的数据、筛选、分页、排序和选中状态；离开 3 分钟内直接复用页面实例，超过 3 分钟后再次进入会重新挂载页面。Redis 仍负责后端 Prometheus 查询缓存，`keep-alive` 只负责避免前端路由切换导致的整页重建。

`node_health_table.columns` 的 PromQL 应返回多个带 `instance` 标签的样本，平台会按 `instance` 去掉端口后的 hostname 回填到节点。例如 `ce_node_load1` 来自 ce_node_exporter 的 `:9199`，适合配置为：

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

当前已支持 `up` 作为状态和节点发现入口，并支持用 `node_panel.blocks` 配置节点详情指标摘要。常见 exporter 指标建议按环境配置为模板：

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
hpc_user_login_session_active{cluster="hanhai22",node="login01",user="alice"} 1
hpc_user_last_login_timestamp_seconds{cluster="hanhai22",user="alice"} 1716000000
hpc_user_zombie_processes{cluster="hanhai22",node="login01",user="alice"} 0
hpc_user_account_locked{cluster="hanhai22",user="alice"} 0
```

脚本规范：

- 定时周期建议 5 到 15 分钟。
- 避免暴露命令行、PID 等高基数字段。
- 写入临时文件后原子替换最终 `.prom` 文件。
- 平台只从 Prometheus 查询，不直接登录登录节点或管理节点。

## 登录节点审计指标（2026-08-24 已验证）

瀚海 22 与瀚海 25 的登录节点审计脚本通过自定义 exporter 的 `:9108/fast` 路径暴露指标。自定义 exporter 会为原始 textfile 指标增加 `node_ext_` 前缀，因此平台查询必须使用 `node_ext_login_node_audit_*`，而不是原始的 `login_node_audit_*`。

已验证的实例与抓取任务：

| 集群 | 登录节点 | Prometheus instance | 用于平台查询的任务 |
| --- | --- | --- | --- |
| 瀚海 22 | `hanhai22-01`、`hanhai22-02` | `hanhai22-0[12]:9108` | `node-metrics-fast-hanhai22` |
| 瀚海 25 | `hanhai25-01`、`hanhai25-02` | `hanhai25-0[12]:9108` | `node-metrics-fast-hanhai25` |

当前基础指标族：

- `node_ext_login_node_audit_last_run_timestamp_seconds`
- `node_ext_login_node_audit_info{action_mode="log|kill"}`
- `node_ext_login_node_audit_host_cpu_percent` / `node_ext_login_node_audit_host_memory_percent`
- `node_ext_login_node_audit_host_cpu_threshold_percent` / `node_ext_login_node_audit_host_memory_threshold_percent`
- `node_ext_login_node_audit_violating_users`
- 有违规用户时还会出现用户违规与进程明细指标。

2026-08-24 验证时，四台节点均返回 `action_mode="kill"`，违规用户数为 `0`。`last_run_timestamp_seconds` 距查询时间约 102 秒，满足建议的 180 秒脚本存活阈值。

### 去重规则

同一 exporter 同时被 `fast` 和 `jobs` 任务抓取。若不限制 `job`，同一节点的同一时刻样本会重复出现；平台展示、告警和归档查询必须限定 `fast` 任务，或按稳定节点标识聚合去重。推荐选择器：

```promql
{job=~"node-metrics-fast-hanhai(22|25)"}
```

例如脚本停跑检查：

```promql
time() - node_ext_login_node_audit_last_run_timestamp_seconds{
  job=~"node-metrics-fast-hanhai(22|25)"
} > 180
```

例如按节点查看当前违规人数：

```promql
node_ext_login_node_audit_violating_users{
  job=~"node-metrics-fast-hanhai(22|25)"
}
```

### 历史查询与保留边界

平台已有 `GET /api/v1/monitoring/query-range`，后续可直接使用它查询趋势；Prometheus 也是这类原始时序的事实来源。已通过 Prometheus `query_range` 验证四台节点存在历史样本：最早样本在 2026-08-24 10:59–11:00（Asia/Shanghai），验证时已累计约 22–23 个分钟级样本。

历史只能追溯到指标首次被 Prometheus 成功采集之后，并受 Prometheus/长期时序库保留策略限制；无法补回该时间点之前的违规事件。展示前应先确认实际保留期，不应假定永久保存。

### 后续平台展示与存储建议

- 当前值和趋势：优先按 `cluster`、`hostname`、`instance` 从 Prometheus 只读查询，在登录节点或集群监控模板中展示。
- 违规事件：如后续需要长期复盘，可由平台按“开始、恢复、持续时长、峰值、规则原因”写入低基数事件表；不应每分钟复制全部原始时序到 PostgreSQL。
- 用户与进程明细：`user`、`pid`、`starttime`，特别是 `command` 标签具有高基数和敏感性。默认不落库、不在普通页面展示完整命令行；如确有审计需求，应脱敏、限制权限并设置独立保留期。
- 处理动作边界：`node_ext_login_node_audit_info{action_mode="kill"}` 只表示脚本配置为可清理模式，不表示已经执行过清理。当前指标集没有“已处理/已清理进程数”的专用计数器；需要复盘实际处理动作时，应以审计脚本日志为准，或后续新增低基数的 `*_actions_total{action,reason}`、`*_last_action_timestamp_seconds` 指标，避免把完整命令行写入时序标签。
- 告警：先使用 `violating_users`、脚本存活时间和按用户聚合后的违规指标。将来接入邮件流水线时，继续以用户/节点/违规原因构成稳定去重键，避免同一 exporter 被多任务抓取造成重复通知。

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
8. 节点详情读取 `node_panel.blocks` 指标面板并展示当前摘要。
9. 集群详情读取 Prometheus 状态摘要并展示运行概览。
10. Redis 缓存观测页。
11. 节点列表显示模板 `node_health_table.columns`。

### 下一步

1. 把 GPU、磁盘、文件系统等指标继续补成 MetricTemplate blocks。
2. 实现指标配置的测试查询/预览。
3. 集群详情展示异常节点 Top N 和 exporter 异常。
4. 增加周期性同步任务。
5. 增加导入预览/待确认节点，降低误导入风险。
