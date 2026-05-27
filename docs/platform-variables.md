# Platform Variables

平台变量是平台内部统一复用的数据语义层。它不等同于一条 Prometheus 指标，也不等同于某个页面字段；它描述“平台认为这个数据是什么、怎么取、怎么转换、怎么展示、怎么缓存、能被哪里复用”。

## 生成路径

当前平台变量的工作流是：

1. 配置文件声明变量。
   - 主配置文件：`configs/platform-variables/variable-patches.json`
   - 每一项配置对应一条 `platform_variables` 记录。
2. 后端启动时归一化配置。
   - 入口：`normalizePlatformVariableConfigs`
   - 行为：缺失变量按配置创建；已存在变量只补齐缺失项或配置中明确要同步的元数据。
   - 配置提供的变量一般使用 `managed_by=config`。
3. 页面、监控模板、作业监控、告警和后台任务通过变量 key/id 引用变量。
   - 展示位置不再自己维护 PromQL、标题、单位、tooltip 等业务语义。
   - 需要查询或采样时，由变量的 `source_type` 和 `config` 决定执行方式。
4. 预览或后台采样会把变量转换成统一样本。
   - 样本带 `variable_key`、集群、节点、对象类型、对象主键、labels、数值/文本/布尔值、时间。
   - 样本可被告警、报表、页面缓存和后续分析复用。

## 变量定义字段

一条变量配置通常包含：

- `key`: 稳定引用名，例如 `job.cpu_usage_percent`。
- `name`: 展示名。
- `source_type`: 数据来源类型，决定变量如何生成。
- `value_type`: 值类型，例如 `number`、`string`、`enum`、`bool`、`table`、`query`。
- `scope_type`: 变量作用对象，例如 `cluster`、`node`、`job`、`storage_pool`。
- `unit`: 单位或前端格式提示。
- `managed_by`: 配置来源，当前配置文件提供的变量使用 `config`。
- `category`: 分类，例如 `job`、`node`、`cluster`、`storage`。
- `visibility`: 普通或高级展示。
- `editable`: 是否允许在前端编辑。
- `lock_fields`: 可编辑变量中仍需锁定的字段。
- `refresh_seconds`: 后台采样建议刷新间隔。
- `retention_seconds`: 样本保留时间。
- `config`: 变量最关键的规则配置。

## source_type 规则

### promql

`source_type=promql` 表示变量来自 Prometheus 查询。

常见配置：

```json
{
  "query": "avg by (site) (node_ext_node_cpu_usage_ratio{site=\"$cluster\"} * 100)",
  "node_query": "avg (node_ext_node_cpu_usage_ratio{site=\"$cluster\",instance=~\"$hostname:.*\"} * 100)",
  "extract_rule": {
    "subject_type": "cluster",
    "subject_key": "{{labels.site|or:$cluster}}",
    "value": "{{value}}",
    "labels": {
      "site": "{{labels.site}}"
    }
  }
}
```

工作方式：

- `query` 是基础查询语句，支持 `$cluster`、`$hostname`、`$rate_window` 等上下文变量。
- `node_query` 用于节点详情等节点级场景。
- `extract_rule` 把 Prometheus 返回的标准样本结构转换成平台变量样本。
- `filters` 可过滤样本，支持 `=`, `!=`, `exists`, `not_exists`, `regex`, `not_regex`。

### job_monitoring

`source_type=job_monitoring` 表示变量参与作业监控组装。

它不是单一类型，而是通过 `config.display_section` 决定用途：

- `job_table`: 作业明细展示字段。
- `job_query`: 作业监控底层查询来源。
- `job_aggregation`: 查询样本写入 Job 对象的聚合规则。
- `job_support_query`: GPU 信息等辅助查询。
- `job_top`: Top 排名配置。
- `job_summary`: 汇总统计配置。

例如展示字段：

```json
{
  "field": "cpu_usage_percent",
  "formatter": "percent",
  "display_order": 17,
  "display_enabled": true,
  "display_section": "job_table"
}
```

这表示：作业明细表读取 Job 对象里的 `cpu_usage_percent` 字段，用百分比格式显示，排序位置为 17。字段名称、格式、tooltip 都来自变量配置，而不是前端硬编码。

例如查询变量：

```json
{
  "kind": "cpu",
  "query": "sum by (job_id) (rate(node_ext_slurm_job_cpu_seconds_total{$unified_node_selector}[$rate_window]))",
  "display_section": "job_query"
}
```

这表示：作业监控执行这条查询，并把结果标记为 `kind=cpu`。后续 `job_aggregation` 规则按同一个 `kind` 决定如何把样本写入 Job。

例如聚合规则：

```json
{
  "kind": "cpu",
  "display_section": "job_aggregation",
  "actions": [
    { "op": "set_field", "target": "cpu" },
    { "op": "touch" }
  ]
}
```

这表示：`kind=cpu` 的样本值写入 Job 的 `cpu` 字段，并刷新观测时间。

### node_health

`source_type=node_health` 表示变量可作为节点健康列表列。

常见配置：

```json
{
  "field": "cpu_usage",
  "query": "node_ext_node_cpu_usage_ratio{site=\"$cluster\"} * 100",
  "display_section": "node_health",
  "display_order": 20,
  "display_enabled": true
}
```

节点健康模板只需要保存 `variable_key`、列 key 和展示类型；查询语句、标题、单位和缓存策略由平台变量提供。

### transform

`source_type=transform` 表示变量由其他平台变量样本计算生成。

常见配置：

```json
{
  "inputs": [
    { "key": "job.cpu_usage_cores", "alias": "cpu", "required": true },
    { "key": "job.allocated_cpu_cores", "alias": "allocated_cpu", "required": true }
  ],
  "transform_rule": {
    "expression": "cpu / allocated_cpu * 100"
  }
}
```

这类变量适合生成健康状态、等级、利用率、文本说明等二次语义。

### datasource / scheduler

- `source_type=datasource`: 数据源发现和同步规则。
- `source_type=scheduler`: 调度器规则，例如有效作业状态集合。

这些也通过平台变量统一管理，避免在同步任务或作业监控代码里写死规则。

## 谁生成了变量

变量不是自动从 Prometheus 全量扫描生成的。当前策略是显式配置：

- `configs/platform-variables/variable-patches.json` 声明“平台需要哪些变量”。
- 启动时写入或更新 `platform_variables`。
- 前端平台变量页面展示这些变量，可以预览执行逻辑和样本。
- 后台采样任务按变量配置周期执行变量，把结果写入 `platform_variable_samples`。

这样做的原因是 Prometheus 样本结构虽然标准，但业务语义不标准。平台需要由配置明确说明：哪个 label 是节点、哪个 label 是 job、哪些指标组成一个作业、哪些字段应该展示、哪些规则表示健康。

## 页面如何使用变量

- 监控模板 block：优先保存 `variable_key`，由变量提供查询、单位、标题、缓存。
- 节点健康配置：列优先保存 `variable_key`，由变量提供节点级查询和显示元数据。
- 作业监控配置：展示字段、查询变量、聚合规则、派生字段优先来自 `job_monitoring` 平台变量。
- 告警规则：可以直接选择平台变量，不必再写 PromQL。
- 后台采样：按变量 `source_type/config/refresh_seconds` 生成样本。

## 判断内容应该放哪里

- 业务语义、PromQL、字段映射、健康规则、阈值、tooltip、单位、格式：放平台变量。
- 页面结构、块顺序、表格列顺序、分页大小、绑定到哪个集群/节点类型：放监控模板和绑定。
- 当前部署默认任务：放 `configs/scheduled-tasks/defaults.json`。
- 通用执行机制、解析器、缓存、权限、API：放代码。
