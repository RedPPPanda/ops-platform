# 数据源配置

数据源定义以本目录下的 JSON 文件为源头。后端会把这些文件同步成数据库投影，用于保留运行态字段和兼容现有查询链路；数据库中的数据源记录不再是业务定义源头。

单个数据源文件示例：

```json
{
  "key": "prometheus-main",
  "name": "Prometheus Main",
  "type": "prometheus",
  "url": "http://127.0.0.1:9090",
  "auth_type": "none",
  "timeout_seconds": 5,
  "description": "",
  "config": {
    "cluster_label": "cluster",
    "instance_label": "instance"
  },
  "cluster_codes": ["hpc-a"]
}
```

也可以使用数组，或 `{ "items": [...] }` 包格式。`key` 是稳定定义标识；前端创建和编辑数据源时会写入独立 JSON 文件。

跨环境配置必须使用 `cluster_codes`。`cluster_ids` 不再作为配置定义引用。
