# 自动化流水线设计

> 文档状态：现行设计参考。

## 1. 目标

平台提供可复用的执行节点，管理员在前端通过画布配置节点、参数、连线和条件，不把具体业务流程硬编码在 Go 或 Vue 中。

第一条目标流程是：

```text
作业超额运行或持续空闲
  -> 加载作业与用户上下文
  -> 通过 Connector 获取用户邮箱
  -> 判断邮箱是否有效
  -> 渲染邮件
  -> 使用已有通知通道发送
```

相同引擎后续可以承载告警处置、存储峰值分析、巡检、外部分析、审批和数据同步。

## 2. 配置与代码的边界

- 代码负责节点能力、输入输出契约、权限、安全和幂等执行。
- 流程定义负责节点顺序、参数、条件、成功/失败分支、超时和重试策略。
- Connector 负责外部地址和密钥，流程只能引用 Connector，不能保存明文凭据。
- 前端读取后端节点注册表，根据 `config_schema` 生成配置表单。
- 节点通过 `output_schema` 声明中文字段名、类型、示例、说明及敏感属性；前端只展示当前节点真正可访问的上游字段。
- 新组合和参数调整不需要改代码；只有新增底层能力时才增加节点执行器。

## 3. 领域模型

### 3.1 Workflow

稳定的流水线身份，包括 key、名称、分类、启停状态和当前发布版本。

### 3.2 WorkflowVersion

保存不可变的发布版本或可编辑草稿。运行实例固定引用启动时的版本，发布新版本不会改变正在执行的流程。

### 3.3 WorkflowRun

一次流水线执行，保存触发来源、输入、运行上下文、当前节点、等待时间、最终输出和错误。

### 3.4 WorkflowStepRun

一次节点执行，保存输入、输出、尝试次数、外部任务 ID、下次轮询时间和错误。外部任务进入 `waiting` 后不占用 HTTP 请求或常驻 goroutine。

## 4. 流程定义格式

```json
{
  "schema_version": 1,
  "nodes": [
    {
      "id": "trigger",
      "type": "manual_trigger",
      "name": "手动触发",
      "config": {}
    },
    {
      "id": "email",
      "type": "resolve_user_email",
      "name": "获取邮箱",
      "config": {
        "username": "{{ trigger.user }}"
      }
    }
  ],
  "edges": [
    {"id": "trigger-email", "from": "trigger", "to": "email", "route": "success"}
  ]
}
```

发布前必须校验节点 ID 唯一、节点类型存在、配置符合 Schema、连线端点存在、只有一个入口、没有不可达节点和业务循环。

## 5. 状态模型

运行和步骤使用统一状态：

- `pending`：等待执行。
- `running`：正在执行。
- `waiting`：已提交外部任务，等待回调、轮询或指定时间。
- `succeeded`：成功。
- `failed`：失败且当前策略不再重试。
- `skipped`：条件不满足。
- `cancelled`：人工取消。
- `timed_out`：超过节点或流程期限。

服务启动后扫描可恢复的 `pending`、`running` 和到期 `waiting` 记录。节点必须使用运行 ID、步骤 ID 和尝试次数构造幂等键。

## 6. 第一批节点

| 类型 | 用途 |
| --- | --- |
| `manual_trigger` | 手动测试与模拟执行 |
| `job_health_trigger` | 作业超额、空闲或健康状态触发 |
| `load_job_context` | 加载作业、用户、集群和节点信息 |
| `resolve_user_email` | 使用本地映射或 Connector 获取邮箱 |
| `http_request` | 调用受控 Connector |
| `condition` | 使用受控表达式选择分支 |
| `render_template` | 渲染邮件或通知内容 |
| `send_notification` | 复用现有邮件、用户邮件、Webhook 和站内信通道 |
| `delay` | 持久化等待到指定时间 |
| `end` | 明确成功、忽略或失败结束 |

外部分析在第二批增加 `submit_external_task` 和 `wait_external_task`，协议复用 `waiting`、`external_task_id`、回调和轮询字段。

## 7. 前端自动化中心

- 入口归入“告警通知 → 自动化流程”，避免增加新的顶层运维菜单。
- 流水线列表：分类、启停、发布版本、最近运行和成功率。
- 可视化编辑器：节点面板、画布、属性面板、变量选择器和校验结果。
- 邮件标题、正文和表达式优先使用“可插入字段”面板，点击中文字段即可插入，原始表达式只作为兼容和高级能力保留。
- 发布管理：草稿、发布、版本差异、复制和回滚。
- 执行历史：按运行展示节点状态、输入输出、耗时、错误和等待原因。
- Connector 管理：URL、认证、超时和密钥引用。

首版画布使用受控有向无环图；循环行为由 delay/轮询节点内部实现，避免配置无限循环。

## 8. 安全与审计

- 禁止任意 Shell、JavaScript、Go 和 SQL 节点。
- HTTP 节点只能引用已授权 Connector。
- 密钥不进入流程 JSON、运行上下文或审计日志。
- 邮箱、Token 和外部返回中的敏感字段按节点输出 Schema 脱敏。
- 发布、停用、重试、取消和人工跳过均写入审计日志。
- 测试执行默认使用 dry-run，发送节点必须再次明确启用真实投递。

## 9. 实施顺序

1. 数据模型、节点注册表、图校验和版本 API。
2. 持久化执行器、手动触发、条件、等待和恢复机制。
3. 用户邮箱与已有通知通道适配。
4. 前端自动化中心、画布、属性配置和执行轨迹。
5. 作业空闲/超额通知模板。
6. 外部分析提交、回调、轮询和超时节点。

## 10. 当前运行接口

- `POST /api/v1/automation/workflows/:id/runs`：使用已启用的发布版本启动运行；`idempotency_key` 相同则返回原运行。
- `DELETE /api/v1/automation/workflows/:id`：无运行记录时物理删除流程和版本；已有运行记录时归档并停用，保留审计链。
- `GET /api/v1/automation/runs`：查询运行列表，可按 `workflow_id` 过滤。
- `GET /api/v1/automation/runs/:run_id`：查询运行及全部节点轨迹。
- `POST /api/v1/automation/runs/:run_id/resume`：人工恢复已到期的等待运行；正常情况下后台 worker 自动恢复。
- `POST /api/v1/automation/runs/:run_id/cancel`：取消等待中或执行中的运行。
- `POST /api/v1/automation/runs/:run_id/retry`：以原输入重新运行失败、超时或已取消的实例。

当前可执行节点为 `manual_trigger`、`job_health_trigger`、`load_job_context`、`resolve_user_email`、`http_request`、`condition`、`render_template`、`send_notification`、`delay` 和 `end`。`http_request` 通过受控 Webhook Connector 发起请求，支持独立超时、JSON 响应解析以及“HTTP 成功但业务未找到”的分支；通知节点复用已有邮件、用户邮件、Webhook 和站内信通道。通知节点可开启延迟汇总：按“工作流、节点、通道和汇总分组标识”持久化合并；作业邮件参考流程按逻辑用户名分组、以邮箱查询结果作为投递地址，因此开发机的测试邮箱映射不会把不同用户误合为一封邮件。每个新消息会延长静默等待，达到 `aggregation_max_wait_cycles` 后不再延后。默认等待 600 秒、最多 6 次，即最长 1 小时。汇总条目可保留原邮件的资源曲线、资源摘要、作业信息、工作目录和查询命令；内嵌图片会按任务改写为独立 CID，防止多张曲线相互覆盖。每个任务还会使用“集群 + 作业 ID + 异常规则”的稳定键在批次内去重；成功投递后写入该任务的重复发送间隔（参考流程为 7 天），因此重复告警不会重新入队或再次推送。批次投递使用固定批次幂等键，服务重启或失败重试不会重复投递已确认成功的邮件。尚未接入执行器的节点在运行时会明确失败，不会被静默跳过。发布校验与运行版本固定机制保证修改草稿不会影响正在执行的实例。

作业通知参考定义位于 `configs/automation-workflows/job-health-email.example.json`。它不是启动时强制写入数据库的业务默认值，管理员可以在前端导入后选择实际通知通道、调整文案、增删条件和重新连线。

当前环境可将该定义发布为停用流程，待以下条件完成后人工启用：`ops-email` SMTP 参数可用且通道已启用、用户邮箱映射已有有效数据、使用测试用户完成一次手动运行。停用的已发布流程不会消费作业健康事件，也不会产生真实邮件。

后台 worker 使用持久化事件游标消费新产生的 `health_change` 作业事件。首次初始化从当前最新事件开始，避免上线时补发历史通知；每个“流程 + 事件”生成稳定幂等键，重复扫描不会重复运行。运行查询接口会对邮箱、密码、Secret、Token 和 Authorization 字段脱敏，数据库中的内部执行上下文仍可供后续节点使用。
