# 告警平台内通知与 GPFS 物理盘告警接入记录

> 文档状态：历史归档。渠道、策略和规则状态必须以当前配置及数据库投影为准。

日期：2026-07-06

## 背景

当前平台还没有配置真实的外部告警渠道，例如 webhook 或邮箱。为了让告警先在平台内可见、可追踪，本次将告警通知默认接入消息中心，并把 GPFS 物理盘状态纳入告警规则。

## 改动目标

1. 所有现有告警默认发送平台内消息。
2. GPFS 物理盘非正常状态接入告警中心。
3. 物理盘告警需要按单块盘生成独立告警对象，避免整组或整集群混在一个事件里。
4. 不启用现有 webhook/email 示例配置，保留后续接真实渠道的空间。

## 配置改动

### 平台内告警通道

新增文件：

- `configs/alert-channels/platform-alerts.json`

通道类型为 `platform`，启用状态为 `true`。

接收人策略：

- 固定通知角色：`admin`、`operator`
- 同时尝试从事件标签中解析用户：`user`、`job_user`、`owner`、`username`、`account`

这样作业类告警可以通知作业用户，存储或系统类告警即使没有用户标签，也会通知管理员和运维人员。

### 全量平台内通知策略

新增文件：

- `configs/alert-notification-policies/all-alerts-platform.json`

策略启用状态为 `true`，匹配状态：

- `firing`
- `acknowledged`
- `resolved`

路由到 `platform-alerts` 通道，重复通知间隔为 1800 秒。

### GPFS 物理盘告警变量

新增文件：

- `configs/platform-variables/gpfs-pdisk-ok-alert.json`

变量查询：

```promql
cluster_ext_gpfs_api_pdisk_ok{site="$cluster"}
```

关键处理：

- `subject_type` 设置为 `gpfs_pdisk`
- `subject_key` 设置为 `{{labels.recovery_group}}/{{labels.pdisk}}`
- `include_raw_labels` 为 `true`
- 开启 `history_enabled`

这样每块物理盘都会形成独立 latest sample 和独立告警指纹。

### GPFS 物理盘告警规则

新增文件：

- `configs/alert-rules/gpfs-pdisk-abnormal.json`

规则逻辑：

- 变量：`gpfs.pdisk.ok.alert`
- 条件：`ok == 0`
- 持续时间：300 秒
- 级别：`critical`
- 范围：`global`

当前原始样本中 `ok=0` 数量为 0，因此该规则已参与评估，但当前不会产生 firing 事件。

## 后端逻辑改动

修改文件：

- `backend/internal/api/alert_rule_state.go`

改动原因：

变量告警原逻辑会对所有样本调用状态更新。对于 GPFS 物理盘这种高基数指标，即使样本正常、也从未异常过，也会创建 `alert_rule_states` 记录，导致手动评估变慢并产生无意义状态数据。

本次增加短路逻辑：

- 如果状态不存在，且当前样本不匹配告警条件，则直接跳过。
- 只有异常样本，或者已有历史状态的样本，才维护 `alert_rule_states`。

效果：

- 正常物理盘不会生成无意义状态记录。
- GPFS 高基数变量可以接入告警评估，不会额外放大状态表写入。

## 验证结果

后端测试：

```bash
go test ./...
```

结果：通过。

配置投影：

- `gpfs.pdisk.ok.alert` 已同步到 `platform_variables`
- `gpfs-pdisk-abnormal` 已同步到 `alert_rules`
- `platform-alerts` 已同步到 `alert_notification_channels`
- `all-alerts-platform` 已同步到 `alert_notification_policies`

采样验证：

- `gpfs.pdisk.ok.alert` latest sample 数量：1154
- `ok=0` 异常样本数量：0

告警评估验证：

```json
{"evaluated":6,"firing":0,"resolved":0,"errors":0}
```

通知分发验证：

```json
{"events":12,"matched":12,"sent":12,"skipped":0,"failed":0,"configured":1}
```

消息中心验证：

- 已生成平台内告警消息 12 条。

服务状态：

- 后端 `/health` 正常。
- 前端 `/jobs` 返回 HTTP 200。

## 注意事项

1. 当前平台内告警已启用，webhook/email 仍保持示例禁用状态。
2. GPFS 物理盘当前没有异常样本，所以新增规则不会显示 firing 事件。
3. 手动“评估告警”当前仍需要约 30 秒，主要来自整体告警评估链路和已有规则；本次已避免 GPFS 正常盘产生大量无效状态写入。
4. 后续如果接入真实 webhook 或邮箱，只需要新增并启用对应通道，再新增或修改通知策略路由。
