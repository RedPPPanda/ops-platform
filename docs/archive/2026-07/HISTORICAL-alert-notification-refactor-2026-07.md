# 告警通知模块整理记录

> 文档状态：历史归档。仅用于追溯当时的迁移边界，不作为当前通知链路说明。

本文记录告警通知模块的实际迁移边界，避免结构调整与通知业务变更混在一起。总体规则参见[架构演进指南](../../architecture/architecture-evolution.md)。

## 当前调用流程

```text
HTTP 手动触发 / 后台定时任务
  -> DispatchAlertNotificationsNow
  -> 加载通知策略和渠道
  -> 筛选待处理告警事件
  -> 匹配策略、状态和渠道
  -> 单条发送或形成摘要组
  -> 渲染通知内容
  -> Email / Webhook / 站内消息发送
  -> 保存 AlertNotificationDelivery
```

当前主要问题是规则判断、数据库操作、内容生成和网络发送集中在 `internal/api` 包，尤其 `alert_notifications_dispatch.go` 同时承担了完整流程。

## 已完成

### 第一批：纯策略规则

已经迁移到 `backend/internal/alert/notification/policy.go`：

- 按 definition key 或公开 key 筛选策略和渠道；
- 告警事件与策略的 severity、status、rule、cluster、hostname 匹配；
- firing/resolved 通知动作判断；
- 摘要聚合配置解析和默认值；
- 聚合适用规则判断；
- 摘要延迟到期判断。

这些函数没有数据库、Redis、HTTP 或网络依赖，并由独立单元测试覆盖。原 `api` 包中的函数暂时作为兼容桥接，调用结果保持不变。

### 第二批：收件人与展示辅助逻辑

已经迁移到 `backend/internal/alert/notification/recipients.go` 和 `presentation.go`：

- 从单条通知和摘要 payload 提取用户名；
- 收件人去空、大小写无关去重并保持原顺序；
- 从 payload 提取通知标题和正文预览；
- 邮箱地址与 Webhook URL 脱敏；
- 投递记录文本按现有字节规则截断。

原 `api` 包继续保留同名兼容函数，数据库收件人映射、用户偏好以及 SMTP 渠道查询仍留在原处，等待 Repository 和 Sender 阶段处理。

### 第三批：Webhook Sender

已经迁移到 `backend/internal/alert/notification/webhook.go`：

- HTTP 方法、URL、Content-Type 和自定义 Header；
- 请求超时；
- 最多读取 4096 字节响应正文；
- 非 2xx HTTP 状态判断；
- `code` / `errcode` 业务错误判断。

Sender 通过 `HTTPDoer` 接口注入客户端，测试覆盖请求配置、HTTP 错误、业务错误、超时和响应大小限制。API 层目前只负责把渠道配置转换为 `WebhookRequest`。

## 后续拆分顺序

### 后续：其他外部发送 Adapter

建立统一发送边界：

```go
type Sender interface {
    Send(ctx context.Context, request SendRequest) (SendResult, error)
}
```

继续实现 Email 和 PlatformMessage Sender；Webhook Sender 已完成。Sender 只负责传输，不读取策略，不自行选择收件人。

邮件及站内消息正文、digest 分组字段中涉及当前正在开发的 Job 节点补全和低利用窗口文案，暂不移动，等业务修改稳定后再处理。

### 第四批：Delivery Repository

集中处理：

- 查询最近一次投递；
- 判断 firing/resolved 是否已成功发送；
- 创建和更新投递记录；
- 查询摘要成员和投递历史。

Repository 接收显式 `*gorm.DB`，不读取 `database.DB` 全局变量。

### 第五批：Notification Service

Service 负责策略、聚合、渲染、发送和投递记录的编排。HTTP Handler 和后台调度任务共同调用 Service。

## 待讨论的现有逻辑

以下事项不属于本轮结构迁移，尚未改变：

1. `configs/alert-channels/feishu-webhook.json` 当前包含完整 Webhook Token。建议轮换现有 Token，并让版本化配置只保存环境变量或密钥引用。
2. Webhook URL 未限制协议和目标地址。建议至少只允许 HTTPS，并根据部署需求决定是否禁止回环、链路本地和内网地址，降低 SSRF 风险。
3. `timeout_seconds` 没有正数范围校验，零或负数可能导致立即超时。建议在渠道保存和配置诊断阶段限制为合理区间，例如 1–60 秒。
4. 当前忽略响应正文读取错误。建议将读取错误记录为发送失败，同时仍保留已知 HTTP 状态。
5. 通用 Webhook 固定检查 `code` / `errcode`。建议将业务成功码字段和允许值做成渠道配置；未配置时只依据 HTTP 状态。

这些调整会改变配置格式、安全限制或失败判定，应单独确认、实施和测试，不与代码搬迁合并。

## 兼容性要求

- 不修改 `/api/v1` 路由。
- 不修改通知渠道、策略和投递记录的 JSON 格式。
- 不修改现有配置文件结构和默认值。
- 不修改 firing/resolved、重复发送和摘要延迟语义。
- 不在结构迁移中调整邮件或飞书文案。
- 每批迁移通过 `go test ./...`、`go vet ./...` 和前端生产构建。
