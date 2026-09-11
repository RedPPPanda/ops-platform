# Slurm 节点异常状态告警

> 文档状态：历史归档。指标、阈值和通知范围必须以当前配置为准。

## 改动时间

2026-07-07

## 监控目标

新增独立监控项：Slurm 节点状态非正常并持续超过 10 分钟时，生成平台告警，并通过现有告警通知策略推送到平台内消息和飞书 webhook。

## 数据来源

新增平台变量：

- 文件：`configs/platform-variables/slurm-node-abnormal-alert.json`
- key：`slurm.node.abnormal.alert`
- PromQL：

```promql
max by (site,node,state) (
  (cluster_ext_slurm_node_state{site="$cluster",state=~"down|drain|drained|draining|fail|failing|unknown|node_fail"} == 1)
  or
  (cluster_ext_slurm_node_info{site="$cluster",state=~"down|drain|drained|draining|fail|failing|unknown|node_fail"} == 1)
)
or
(
  0 * max by (site,node,state) (
    (cluster_ext_slurm_node_state{site="$cluster",state!~"down|drain|drained|draining|fail|failing|unknown|node_fail"} == 1)
    or
    (cluster_ext_slurm_node_info{site="$cluster",state!~"down|drain|drained|draining|fail|failing|unknown|node_fail"} == 1)
  )
)
```

变量按 `node` 生成告警对象，保留原始 labels，采样周期为 60 秒。异常状态返回 `1`，正常状态返回 `0`，避免节点恢复后旧异常 latest 样本残留。

## 告警规则

新增告警规则：

- 文件：`configs/alert-rules/slurm-node-abnormal-sustained.json`
- key：`slurm-node-abnormal-sustained`
- 名称：`Slurm 节点状态持续异常`
- 变量：`slurm.node.abnormal.alert`
- 作用范围：`global`，覆盖所有集群
- 条件：值等于 `1`
- 持续时间：`600` 秒
- 级别：`warning`

## 通知路径

该规则不单独绑定通知渠道，而是复用现有全量告警通知策略：

- 平台内消息：`configs/alert-notification-policies/all-alerts-platform.json`
- 飞书 webhook：`configs/alert-notification-policies/all-alerts-feishu.json`

因此规则触发后会进入告警事件，并由告警通知分发任务推送到平台消息中心和飞书。
