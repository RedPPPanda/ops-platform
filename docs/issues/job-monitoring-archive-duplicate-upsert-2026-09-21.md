# TODO: job_monitoring_archive duplicate upsert

记录时间：2026-09-21 14:17（开发机）

现象：`job_monitoring_archive` 批量写入时出现 PostgreSQL `SQLSTATE 21000`：

```text
ON CONFLICT DO UPDATE command cannot affect row a second time
```

受影响语句是对归档/监控定义相关表的批量 `INSERT ... ON CONFLICT DO UPDATE`。同一批输入中存在重复冲突键，导致 PostgreSQL 拒绝在一次语句内重复更新同一目标行。

本次仅记录，不在 Job Health cutover 范围内修复。后续独立排查：

- 定位产生重复键的上游聚合或批量构造逻辑；
- 在写入前按实际唯一键去重，并保留冲突记录统计；
- 增加重复键回归测试；
- 确认修复不会改变归档数据语义。

该问题只有在确认影响 Job Health 数据正确性时，才应作为 Job Health 迁移阻断项处理。
