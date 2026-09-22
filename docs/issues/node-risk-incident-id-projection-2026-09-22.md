# TODO: Node Risk incident_id projection column

记录时间：2026-09-22（开发机发布前验收）

现象：Node Risk Shadow 观测记录中的 `data.incident_state.incident_id`
能够稳定保存节点 Incident identity，但部分记录的顶层
`extension_shadow_supplement_observations.incident_id` 列为空。

影响范围：可能影响依赖顶层索引列聚合 Incident 的诊断列表和汇总接口。
当前不影响 Node Risk 的 Critical/D2 计算、State、Notification 或 Sender；
JSON evidence 中的 Incident identity 仍然存在。

本版本仅记录，不修改运行逻辑或历史数据。后续独立处理：

- 修正诊断记录持久化时的 Incident ID 投影；
- 为 struct 形式的 `incident_state` 增加持久化回归测试；
- 评估历史记录是否需要只读派生兼容，而不是覆盖原始记录。

该问题只有在确认诊断接口是本版本发布的强依赖，或影响 Node Risk 状态判断时，
才升级为发布阻断项。
