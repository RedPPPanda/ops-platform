# 监控模板绑定配置

监控模板绑定定义以本目录下的 JSON 文件为源头。后端会把这些文件同步成数据库投影；历史数据库里的绑定不会参与监控页面、节点表格或作业监控渲染。

单个绑定文件示例：

```json
{
  "key": "hpc-a-performance",
  "template_key": "cluster-performance",
  "target_type": "cluster",
  "cluster_code": "hpc-a",
  "selector": {},
  "priority": 100,
  "enabled": true
}
```

也可以使用数组，或 `{ "items": [...] }` 包格式。`key` 是稳定定义标识；前端创建、编辑和导入监控模板绑定时会写入独立 JSON 文件。

跨环境配置必须使用 `template_key`、`cluster_code` 和 `node_hostname`。`template_id`、`cluster_id`、`node_id` 不再作为配置定义引用。
