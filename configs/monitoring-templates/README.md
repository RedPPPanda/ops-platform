# Monitoring Template Files

监控模板可以放在这个目录下，文件名对应导入来源，例如：

- `unified_exporter.json`

当文件存在且格式有效时，后端导入接口会优先读取这里的模板；文件不存在时才使用 Go 代码里的兼容内置模板。

基础结构：

```json
{
  "messages": ["从配置文件导入监控模板"],
  "templates": [
    {
      "name": "{{prefix}} 新 Exporter 性能监控",
      "type": "cluster_panel",
      "description": "基于 node_ext 指标展示集群性能趋势",
      "priority": 100,
      "config": {
        "title": "性能监控",
        "blocks": [
          {
            "key": "cpu_usage",
            "title": "集群平均 CPU 使用率",
            "type": "line_chart",
            "display_type": "line_chart",
            "unit": "%",
            "query": "avg by (site) (node_ext_node_cpu_usage_ratio{site=\"$cluster\"} * 100)"
          }
        ]
      }
    }
  ]
}
```

`{{prefix}}` 会在导入时替换为当前集群编码，例如 `cluster-a`。

`unified_exporter.json` 是跨集群通用模板源，包含性能、加速卡、硬件、节点监控列表、节点详情和 GPFS 存储监控模板。新环境应在监控模板页面选择实际集群并导入标准监控模板；导入时仅为所选集群创建绑定，不依赖任何预置集群名称。

面板模板约定：

- `cluster_panel`、`gpu_panel`、`hardware_panel`、`storage_panel`、`job_panel`、`node_panel` 使用 `config.blocks`。
- `node_health_table` 使用 `config.columns`。
- `display_type: "line_chart"` 使用 `query_range` 查询，适合 CPU、内存、GPU、GPFS 吞吐等趋势。
- `display_type: "table"` 使用一组 instant query 合并成表格，适合 Storage Pool、物理盘、Fileset 等带标签维度的数据。
- 趋势类 `blocks` 优先保存 `variable_key`，由平台变量统一提供名称、单位、PromQL、节点级 PromQL、缓存 TTL 和展示元数据。
- 表格块可配置 `page_size` 和 `page_sizes`，前端会按模板决定默认每页条数和分页可选项。
- 表格列支持 `format: "bytes"`、`ratio_percent`、`percent`、`number`、`status` 等前端格式化。
- `job_panel.config.job_monitoring` 用于作业监控页配置，支持 `idle_cpu_usage_percent`、`overloaded_cpu_usage_percent`、`show_unbounded_memory`、`columns`、`queries` 和 `aggregation_rules`；业务数据通过 `variable_key` 引用平台变量。
- `job_monitoring.columns` 只保存展示列引用和页面覆盖项，字段路径、名称、格式化和 tooltip 默认来自平台变量，例如 `{ "variable_key": "job.id", "enabled": true }`。
- `job_monitoring.columns` 支持 `tooltip_template` 和 `tooltip_variables`。`tooltip_template` 配置文案结构，`tooltip_variables` 配置变量名、来源字段、格式和列表分隔符，例如 `{"name":"items","source":"nodes","format":"list","join":", "}` 后可在模板中使用 `{{items}}`。
- `job_monitoring.derived_fields` 用于定义作业明细派生字段，例如 `health`、`health_message`、`allocation_help`。支持按字段条件匹配后输出固定值或模板文案，模板变量格式为 `{{cpu|cores}}`、`{{allocated_cpu|cores}}`、`{{cpu_usage_percent|percent}}`。
- `job_monitoring.queries` 定义作业明细聚合用的数据来源，模板只保存 `variable_key` 和启用状态，由平台变量提供 `kind`、`title`、`query`、`description`；后端按 `kind` 将多条查询结果归并到同一个 Job。
- `job_monitoring.aggregation_rules` 模板只保存聚合规则变量的 `variable_key`，具体 actions 由平台变量维护。
- `job_monitoring.aggregation_rules` 定义同 `kind` 查询结果如何写入 Job 对象。新配置优先保存 `variable_key`，由 `config.usage=job_aggregation` 的平台变量提供 `actions`。
- 作业查询支持变量：`$cluster`、`$rate_window`、`$job_id_label`、`$user_label`、`$node_label`、`$role_label`、`$unified_selector`、`$unified_node_selector`。

新模板文件只维护 `blocks`。历史 `panels/trends` 不再作为运行时配置格式维护。
