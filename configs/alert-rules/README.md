# 告警规则配置

告警规则定义以本目录下的 JSON 文件为源头。后端会把这些文件同步成数据库投影，告警状态和告警事件仍保存在数据库中；数据库中的告警规则记录不再作为业务定义源头。

单个规则文件示例：

```json
{
  "key": "cluster-cpu-high",
  "name": "集群 CPU 使用率过高",
  "rule_type": "variable",
  "variable_key": "cluster.cpu_usage_percent",
  "scope_type": "cluster",
  "cluster_code": "hpc-a",
  "operator": ">",
  "threshold": 90,
  "for_seconds": 300,
  "severity": "warning",
  "unit": "%",
  "limit": 10,
  "priority": 100,
  "enabled": true,
  "description": ""
}
```

PromQL 规则可使用 `data_source_key` 指向数据源配置，节点范围可使用 `node_hostname`。也可以使用数组，或 `{ "items": [...] }` 包格式。`key` 是稳定定义标识；前端创建和编辑告警规则时会写入独立 JSON 文件。

跨环境配置必须使用 `data_source_key`、`variable_key`、`cluster_code` 和 `node_hostname`。`data_source_id`、`variable_id`、`cluster_id`、`node_id` 不再作为配置定义引用。

告警评估由 `configs/scheduled-tasks/alert_rule_evaluation.json` 中的调度任务周期执行。该任务的 `source.data_source_keys`、`source.cluster_codes`、`query.rule_keys`、`query.variable_keys` 和 `policy.evaluate_*` 字段用于控制评估范围；告警状态和持续时间判断写入 `alert_rule_states`，最终事件写入 `alert_events`。
