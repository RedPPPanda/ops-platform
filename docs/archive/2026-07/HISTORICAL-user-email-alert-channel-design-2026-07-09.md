# 用户邮件告警通道设计大纲

> 文档状态：历史归档。邮件链路的实际启用状态以当前通知配置和任务状态为准。

日期：2026-07-09

## 背景

当前平台已经支持告警事件、平台内消息、飞书 webhook 和基础邮件通道。现有邮件通道更适合固定收件人，例如管理员、运维组或兜底通知，不适合直接承载“按作业用户动态投递”的场景。

用户邮件告警需要解决的问题是：

- 告警对象中通常只有作业用户、配额用户或责任用户。
- 邮件收件人需要从 `user -> email` 映射中解析。
- 用户邮箱一般变化不频繁，适合在平台内维护本地映射，并支持定期同步外部系统。
- 同一个用户可能触发多种告警，但收件邮箱应复用同一份用户邮箱映射。

因此建议新增独立的“用户邮件告警通道”，不要把动态用户收件逻辑混入默认管理员邮件通道。

## 目标

第一阶段目标：

1. 平台内维护用户邮箱映射表。
2. 新增用户邮件通知通道，支持从告警事件中解析用户并发送邮件。
3. 用户邮件通道与管理员邮件通道分离。
4. 告警通知策略可以选择是否启用用户邮件通道。
5. 每次投递都记录解析结果、发送状态和错误信息。

后续目标：

1. 支持从外部用户系统定期同步邮箱。
2. 支持手工修正、禁用、重新同步单个用户。
3. 支持用户通知偏好，例如只收严重告警、是否接收恢复通知。
4. 支持用户维度的告警汇总邮件。

## 模块边界

### 管理员邮件通道

用途：

- 运维组固定收件。
- 系统级告警。
- 用户邮件解析失败后的兜底通知。

特点：

- 收件人固定配置。
- 不依赖告警事件中的用户字段。
- 不负责维护用户邮箱。

### 用户邮件通道

用途：

- 作业闲置、作业超额、用户配额、用户相关存储告警。
- 未来其他能明确归属到用户的告警。

特点：

- 收件人动态解析。
- 从告警事件 labels、annotations 或 subject 中读取用户。
- 通过平台内 `user -> email` 映射表找到邮箱。
- 查不到邮箱时记录为跳过或失败，不影响其他通道投递。

### 平台内消息

用途：

- 保留平台内可追踪记录。
- 支持管理员查看全局事件。
- 支持用户登录平台后查看自己的消息。

特点：

- 不替代用户邮件。
- 与用户邮件可以同时启用。

## 推荐数据表

### `user_email_mappings`

只维护用户与邮箱的映射，不按告警类型维护。

最小字段：

```text
id
username
email
enabled
updated_at
```

推荐字段：

```text
id
username
email
source
last_synced_at
enabled
created_at
updated_at
```

字段说明：

- `id`：数据库主键，便于更新、删除和关联日志。
- `username`：平台、Slurm 或集群侧用户，例如 `xiajy`。
- `email`：用户邮箱。
- `source`：邮箱来源，例如 `manual`、`external_api`、`ldap`。
- `last_synced_at`：最近一次从外部系统同步的时间。
- `enabled`：是否启用该邮箱映射。
- `created_at` / `updated_at`：审计字段。

暂不建议第一阶段加入过多用户资料字段，例如部门、手机号、显示名。用户邮件通道只需要解决收件人解析，不应该扩展成完整用户画像系统。

### 可选：同步日志表

如果后续接外部用户系统，建议增加同步日志：

```text
user_email_sync_runs
- id
- source
- status
- total_count
- created_count
- updated_count
- disabled_count
- error_message
- started_at
- finished_at
```

用途：

- 排查同步是否成功。
- 确认某次同步更新了多少邮箱。
- 避免“邮箱为什么没更新”无法追踪。

## 告警投递链路

推荐链路：

```text
告警规则评估
-> 生成或更新 alert_events
-> 告警通知分发任务扫描待投递事件
-> 匹配通知策略
-> 路由到多个通道
   -> platform 平台内消息
   -> feishu webhook
   -> email_admin 管理员邮件
   -> email_user 用户邮件
-> 用户邮件通道解析 username
-> 查询 user_email_mappings
-> 发送邮件
-> 写入 alert_notification_deliveries
```

用户邮件通道的解析流程：

```text
alert_event
-> 读取 user 字段
-> 查 user_email_mappings
-> enabled = true 且 email 非空
-> 生成邮件收件人
-> 渲染邮件模板
-> 发送
-> 记录投递结果
```

用户字段优先级建议：

```text
labels.user
labels.job_user
labels.owner
labels.username
annotations.user
subject labels
```

第一阶段可以先支持 `labels.user` 和 `labels.job_user`，后续再做可配置化。

## 通知策略配置

用户邮件通道应该作为单独 channel 类型，例如：

```json
{
  "key": "user-email-alerts",
  "name": "用户邮件告警",
  "type": "user_email",
  "enabled": true,
  "config": {
    "smtp_channel_key": "default-email",
    "recipient_user_fields": ["user", "job_user", "owner", "username"],
    "missing_recipient_action": "skip",
    "fallback_channel_key": "admin-email-alerts"
  }
}
```

说明：

- `smtp_channel_key`：复用底层 SMTP 配置，避免重复维护 SMTP host、账号、密码。
- `recipient_user_fields`：从告警事件中提取用户字段。
- `missing_recipient_action`：找不到邮箱时如何处理，建议第一阶段为 `skip` 并记录原因。
- `fallback_channel_key`：可选，找不到邮箱或发送失败时通知管理员。

通知策略中可以按规则启用用户邮件：

```json
{
  "rule_keys": [
    "job-health-idle-sustained",
    "job-health-overloaded-sustained"
  ],
  "channels": [
    "platform-alerts",
    "user-email-alerts"
  ],
  "aggregation": {
    "enabled": true,
    "delay_seconds": 300,
    "group_by": ["cluster", "user", "rule_key"]
  }
}
```

## 邮件内容

用户邮件应该包含完整可执行信息，不能只给摘要后让用户回平台查。

作业类告警建议包含：

- 告警名称。
- 告警级别。
- 集群。
- 用户。
- 作业 ID。
- 作业名。
- 分区。
- 节点。
- 当前状态。
- 触发原因。
- 首次触发时间。
- 最近触发时间。
- 建议处理动作。

汇总邮件可以按用户聚合，但同一封邮件内要包含完整明细。例如：

```text
【warning】作业资源异常汇总

用户：xiajy
集群：hanhai22
告警数量：3

1. 作业持续疑似闲置
   作业 ID：1031048
   作业名：train.sh
   分区：gpu
   节点：gnode18
   首次触发：2026-07-09 10:12:00
   最近触发：2026-07-09 10:17:00
   原因：窗口期内低利用率占比超过阈值

2. 作业持续疑似超额
   作业 ID：1031061
   作业名：run.py
   分区：cpu
   节点：cnode04
   首次触发：2026-07-09 10:13:00
   最近触发：2026-07-09 10:18:00
   原因：CPU 使用长期超过申请资源
```

## 外部用户系统同步

建议采用“本地表优先，外部系统定期同步”的方式。

链路：

```text
外部用户接口
-> 平台定时同步任务
-> 更新 user_email_mappings
-> 告警发送时只查本地表
```

这样告警投递不依赖外部接口实时可用。

同步策略：

- 默认每 6 小时或每天同步一次。
- 支持手动触发同步。
- 支持单个用户重新同步。
- 外部接口失败时保留旧数据。
- 不因为同步失败清空已有邮箱。

如果外部接口支持按用户名查询，也可以增加按需补全：

```text
发送告警时本地查不到邮箱
-> 调用外部接口查询该用户
-> 查询成功则写入本地表
-> 再发送邮件
```

但按需补全必须设置超时和缓存，避免拖慢告警分发任务。

## API 设计

第一阶段建议提供管理 API：

```text
GET    /api/v1/user-email-mappings
POST   /api/v1/user-email-mappings
PUT    /api/v1/user-email-mappings/:id
DELETE /api/v1/user-email-mappings/:id
POST   /api/v1/user-email-mappings/:id/disable
POST   /api/v1/user-email-mappings/:id/enable
```

后续同步 API：

```text
POST /api/v1/user-email-mappings/sync
GET  /api/v1/user-email-mappings/sync-runs
POST /api/v1/user-email-mappings/resolve
```

`resolve` 用于调试某个用户名最终会解析到哪个邮箱：

```json
{
  "username": "xiajy",
  "email": "xiajy@example.com",
  "enabled": true,
  "source": "external_api",
  "last_synced_at": "2026-07-09T10:00:00+08:00"
}
```

所有 API 必须走平台登录鉴权，并增加权限控制，例如：

- `user_email_mapping_read`
- `user_email_mapping_write`
- `user_email_mapping_sync`

## 安全要求

1. SMTP 密码、外部 API token 不应明文返回前端。
2. 用户邮箱属于敏感信息，普通用户不应能查看全量邮箱表。
3. 用户只能看到自己的邮箱配置，管理员和运维人员可以维护全量映射。
4. 外部同步接口需要超时、失败重试和错误记录。
5. 投递日志可以记录收件邮箱，但前端展示时可按权限脱敏。
6. 不允许未鉴权接口直接触发用户邮件发送。

## 与现有告警汇总的关系

用户邮件通道应该复用现有告警汇总能力。

推荐规则：

- 对作业闲置、作业超额这类高频用户告警，按 `cluster + user + rule_key` 汇总。
- 延迟 5 分钟发送，减少同一用户短时间内收到多封邮件。
- 邮件正文必须包含完整明细。
- 平台内投递记录要能看到该次汇总包含哪些告警事件。

当前已实现的 digest API 可以作为后续用户邮件通道的查询和审计基础。

## 分阶段实施

### 第一阶段：本地邮箱映射与用户邮件通道

1. 新增 `user_email_mappings` 数据模型和迁移。
2. 新增邮箱映射管理 API。
3. 新增用户邮件通道类型 `user_email`。
4. 用户邮件通道复用现有 SMTP 邮件发送能力。
5. 告警通知策略支持路由到用户邮件通道。
6. 投递日志记录用户解析结果。
7. 对作业闲置、作业超额告警启用用户邮件汇总。

### 第二阶段：前端管理页面

1. 增加用户邮箱映射列表。
2. 支持搜索用户名和邮箱。
3. 支持新增、编辑、启用、禁用。
4. 支持查看最近同步时间和来源。
5. 支持解析测试。

### 第三阶段：外部接口同步

1. 新增外部用户接口配置。
2. 新增定时同步任务。
3. 新增同步日志。
4. 支持手动同步和单用户同步。
5. 同步失败时保留旧数据并告警。

### 第四阶段：用户通知偏好

1. 支持用户级别的通知偏好。
2. 支持按告警级别过滤。
3. 支持只发 firing，不发 resolved。
4. 支持静默时间段。

## 待确认问题

实施前需要确认：

1. 用户名是否与 Slurm 用户名完全一致。
2. 用户邮箱的权威来源是什么，是外部 API、LDAP，还是手工维护。
3. SMTP 通道是否已经有可用配置。
4. 用户邮件是否需要只推送作业类告警，还是也包括配额、存储等用户归属告警。
5. 找不到邮箱时是否需要兜底通知管理员。
6. 邮件是否允许包含平台链接，还是只发送纯文本完整信息。

## 推荐默认方案

当前阶段建议默认采用：

- 用户邮箱先由平台本地表维护。
- 用户邮件通道单独配置。
- 底层 SMTP 配置复用现有邮件通道。
- 作业闲置和作业超额先接入用户邮件汇总。
- 汇总维度为 `cluster + user + rule_key`。
- 汇总延迟为 5 分钟。
- 恢复事件不主动邮件推送，只在平台内标记状态。
- 找不到邮箱时记录 `skipped/no_recipient`，同时可选通知管理员。

## 当前实现状态

已完成第一阶段主体能力：

1. 新增 `user_email_mappings` 数据模型，后端启动时自动迁移。
2. 新增用户邮箱映射管理 API：
   - `GET /api/v1/alert-notifications/user-email-mappings`
   - `POST /api/v1/alert-notifications/user-email-mappings`
   - `PUT /api/v1/alert-notifications/user-email-mappings/:id`
   - `DELETE /api/v1/alert-notifications/user-email-mappings/:id`
   - `POST /api/v1/alert-notifications/user-email-mappings/:id/enable`
   - `POST /api/v1/alert-notifications/user-email-mappings/:id/disable`
   - `POST /api/v1/alert-notifications/user-email-mappings/resolve`
3. API 已接入平台登录鉴权和告警通知读写权限。
4. 新增 `user_email` 通知通道类型。
5. `user_email` 通道支持：
   - 从 digest payload 中读取用户。
   - 从告警事件 labels 中读取用户。
   - 按 `recipient_user_fields` 配置用户字段。
   - 查询本地 `user_email_mappings`。
   - 复用已有 SMTP 邮件通道发送。
   - 找不到邮箱时按 `missing_recipient_action` 跳过或失败。
6. 新增默认禁用的通道配置示例：
   - `configs/alert-channels/user-email-alerts.json`
7. 前端“告警通知配置”页面新增“用户邮箱”标签页，支持邮箱映射的搜索、新增、编辑、启用、停用和删除。
8. 前端通知通道编辑器已支持 `user_email` 类型。
9. 新增外部用户接口同步配置，位置在“告警通知配置 -> 用户邮箱 -> 外部用户接口”。
10. 新增同步配置 API：
   - `GET /api/v1/alert-notifications/user-email-sync/config`
   - `PUT /api/v1/alert-notifications/user-email-sync/config`
11. 新增手动同步 API：
   - `POST /api/v1/alert-notifications/user-email-sync/run`
12. 新增同步记录 API：
   - `GET /api/v1/alert-notifications/user-email-sync/runs`
13. 新增同步日志表 `user_email_sync_runs`。
14. 新增同步配置表 `user_email_sync_configs`。
15. 新增定时任务类型 `user_email_sync` 和默认禁用配置：
   - `configs/scheduled-tasks/user_email_sync.json`
16. 前端用户邮箱页支持保存外部接口 URL、Headers、字段路径、手动同步和查看最近同步记录。

外部接口当前支持：

- `GET` 请求。
- `POST` 请求，支持 `request_body` 中使用 `{{username}}` 模板。
- 自定义 Headers。
- 多个外部用户接口配置。
- `items_path` 指定用户列表路径，例如 `data.items`。
- `username_path` 指定用户名字段路径，例如 `username`。
- `email_path` 指定邮箱字段路径，例如 `email`。
- `user_query_param` 支持单用户按需同步时追加查询参数。
- `disable_missing` 控制外部接口缺失的用户是否自动禁用。
- 单用户按需同步 API：
  - `POST /api/v1/alert-notifications/user-email-sync/run-one`
- 多同步源管理 API：
  - `GET /api/v1/alert-notifications/user-email-sync/configs`
  - `POST /api/v1/alert-notifications/user-email-sync/configs`
  - `PUT /api/v1/alert-notifications/user-email-sync/configs/:id`
  - `DELETE /api/v1/alert-notifications/user-email-sync/configs/:id`
- 用户通知偏好 API：
  - `GET /api/v1/alert-notifications/user-notification-preferences`
  - `POST /api/v1/alert-notifications/user-notification-preferences`
  - `DELETE /api/v1/alert-notifications/user-notification-preferences/:id`
- 用户邮件通道支持 `retry_attempts` 和 `retry_delay_seconds`。
- 用户邮件通道支持 `fallback_channel_key`，找不到邮箱时可以兜底转给管理员通道。
- 用户邮件通道支持 `respect_user_preferences`，默认遵守用户通知偏好。

示例返回：

```json
{
  "data": {
    "items": [
      { "username": "xiajy", "email": "xiajy@example.com" },
      { "username": "gurongjian", "email": "gurongjian@example.com" }
    ]
  }
}
```

尚未完成：

1. 用户通知偏好前端管理页。
2. 多外部接口前端管理页目前只有后端 API，当前前端仍以默认配置为主。
3. 更复杂的 JSONPath，例如数组下标、过滤表达式。
4. 邮件失败后的异步延迟重试队列；当前为发送时同步重试。
