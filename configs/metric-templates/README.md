# 监控模板配置

监控模板定义以本目录下的 JSON 文件为源头。后端会把这些文件同步成数据库投影，供现有绑定、诊断和监控渲染链路读取；数据库中的监控模板记录不再作为业务定义源头。

单个模板文件示例：

```json
{
  "key": "cluster-performance",
  "name": "集群性能监控",
  "type": "cluster_panel",
  "enabled": true,
  "description": "",
  "config": {
    "title": "性能监控",
    "blocks": []
  }
}
```

也可以使用数组，或 `{ "items": [...] }` 包格式。`key` 是稳定定义标识；前端创建、编辑和导入监控模板时会写入独立 JSON 文件。
