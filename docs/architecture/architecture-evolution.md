# Ops Platform 架构演进指南

> 文档状态：现行架构规范。涉及模块边界、数据所有权和渐进重构时以本文为准。

## 1. 目的

本文用于指导平台在不中断现有功能的前提下，从当前“按文件拆分的单体”逐步演进为“按业务域隔离的模块化单体”。

本次演进不改变以下基本方向：

- 保持单体部署，不为了目录整洁拆微服务。
- 保持 HTTP API、数据库结构和配置格式向后兼容。
- 继续坚持“框架提供机制，业务内容由配置装配”。
- 每次迁移只覆盖一个可验证边界，不进行全仓一次性搬迁。

## 2. 当前基线

截至 2026-07-28：

- 后端约 4.5 万行 Go 代码。
- `backend/internal/api` 包含约 187 个文件、3.8 万行代码。
- 多数 HTTP 处理、数据库访问、Prometheus 查询、缓存、配置同步和业务计算处于同一个 Go 包。
- 前端已部分采用 `view + module/composable + component`，但仍有超过 600 行的页面和通用展示文件。
- 配置文件、数据库投影和管理页面编辑之间存在双向同步能力，需要进一步明确数据所有权。

文件数量不是主要问题。主要风险是同一包内缺少编译期边界，任何文件都可以依赖其他文件的内部实现，修改影响范围难以判断。

## 3. 目标结构

目标是模块化单体，而不是严格套用形式化分层。一个业务域可以包含 HTTP、业务逻辑、持久化和外部适配器，但对外只暴露少量入口。

```text
backend/internal/
  app/                    # 进程级依赖组装
  identity/               # 用户、角色、权限、登录审计
  asset/                  # 集群与节点资产
  monitoring/             # 指标查询、缓存和监控上下文
  job/
    monitoring/           # 当前作业查询与计算流水线
    archive/              # 当前态、事件和历史归档
  alert/
    rule/
    event/
    notification/
  configuration/
    variable/             # 平台变量
    template/             # 监控模板和绑定
    projection/           # 文件到数据库的投影
  scheduler/              # 调度机制与任务适配器
  transport/http/         # 最终的 HTTP 组合入口
```

该目录是目标，不要求一次性创建全部空包。只有当一组代码形成清晰边界并有测试保护时才迁移。

## 4. 模块内部规则

### 4.1 HTTP Handler

Handler 只负责：

1. 解析和校验 HTTP 输入。
2. 从认证上下文构造调用者范围。
3. 调用业务服务。
4. 将领域错误映射为 HTTP 状态码和响应。

Handler 不应直接拼装 PromQL、执行 GORM 查询、读写 Redis 或触发文件投影同步。

### 4.2 Service

Service 负责用例编排和业务规则。定时任务和 HTTP Handler 应复用同一个 Service，而不是互相调用。

Service 接收 `context.Context`，并通过构造函数取得依赖。新代码不得直接依赖 `database.DB` 或 `database.RDB` 全局变量。

### 4.3 Repository 与外部适配器

- Repository 负责 PostgreSQL 持久化，不包含 HTTP 表达。
- Prometheus Client 负责查询执行和协议转换，不决定业务阈值。
- Cache 负责键、TTL 和序列化策略，不作为业务数据唯一来源。
- Email/Webhook Adapter 负责发送，不决定通知对象和策略。

只有存在替换实现或独立测试价值时才定义接口。禁止为每个函数机械创建单方法接口。

## 5. 依赖管理

应用启动入口负责组装长生命周期依赖：

```go
type Dependencies struct {
    Config *config.Config
    DB     *gorm.DB
    Redis  *redis.Client
}
```

当前 `internal/app.Dependencies` 是渐进迁移的组合根。数据库包全局变量暂时保留，供未迁移模块兼容使用；新模块应接收完整依赖或自己需要的最小依赖。

依赖方向应保持：

```text
cmd/server
  -> app + router
  -> domain handlers/services
  -> repositories/adapters
```

领域模块不得依赖 `cmd/server` 或路由组合层。

## 6. 配置与数据所有权

所有配置对象必须声明来源和写入规则：

| 数据类型 | 事实来源 | 数据库角色 | 写入方式 |
| --- | --- | --- | --- |
| 部署随附默认配置 | Git 中的 `configs/` | 可重建投影 | 代码评审后发布 |
| 页面创建的用户配置 | PostgreSQL | 主数据 | API CRUD |
| 配置导出文件 | PostgreSQL | 主数据 | 显式导出操作 |
| 业务运行记录 | PostgreSQL | 主数据 | Service/Repository |
| 短期查询结果 | Redis | 可丢弃缓存 | Cache Adapter |
| 上游原始时序指标 | Prometheus | 外部采集源 | 平台只读 |
| 产品保留的时序与汇总 | PostgreSQL | 业务读模型 | 定时采集、幂等采点和汇总 |

普通读请求应读取已经生效的配置快照，不应隐式执行文件扫描和数据库写入。配置投影同步最终应只由以下入口触发：

- 进程启动初始化；
- 管理员显式同步；
- 将来可选的文件变更事件。

在完成同步语义梳理前，保留当前隐式同步行为以确保兼容，不做仓促删除。

## 7. 作业监控目标流水线

作业监控应逐步形成类型明确的处理阶段：

```text
权限与集群范围
  -> 加载变量和模板快照
  -> 构造查询计划
  -> 批量执行 Prometheus 查询
  -> 标准化原始样本
  -> 按稳定 Job 标识聚合
  -> 计算衍生资源值
  -> 评估健康状态
  -> 排序、分页和响应投影
```

阶段之间使用结构体传递数据，避免依赖对共享 `map[string]any` 的隐式修改顺序。迁移时先抽纯计算阶段，再迁移 I/O，最后移动包。

## 8. 前端组织规则

前端沿用现有方向：

- `views/`：路由页面和布局组合。
- `modules/<domain>/`：页面状态、请求编排和领域展示逻辑。
- `components/<domain>/`：有独立交互或可复用的视觉单元。
- `api/`：HTTP 类型和请求封装，不包含页面状态。

满足以下任一条件才拆文件：可独立测试、可复用、拥有独立状态生命周期、代表稳定业务概念。不要仅按行数机械拆分。

`display.ts`、`config.ts` 等文件超过一个业务概念后，应按 `formatters`、`healthStatus`、`columnSchema`、`resourceUsage` 等语义拆分。

## 9. 渐进迁移计划

### 阶段 0：基线与护栏

- 保证 `go test ./...` 通过。
- 保证 `npm run build` 通过。
- 引入应用依赖组合根。
- 新代码不再增加对数据库全局变量的直接引用。
- 记录每个模块迁移前后的接口与关键查询结果。

### 阶段 1：告警通知试点

选择告警通知作为首个完整业务域试点：

1. 固化现有 Handler 测试和通知选择规则测试。
2. 提取渠道、策略选择和消息渲染的纯业务逻辑。
3. 提取 delivery Repository。
4. 提取 Email、Webhook、平台消息 Adapter。
5. Handler 与定时任务共同调用 Notification Service。
6. 保持路由、响应 JSON 和数据库表不变。

实际拆分进度和兼容边界见[历史告警通知重构记录](../archive/2026-07/HISTORICAL-alert-notification-refactor-2026-07.md)。

### 阶段 2：配置投影

1. 统一投影注册、状态和同步接口。
2. 区分“读取快照”和“同步文件”。
3. 建立依赖顺序和失败状态测试。
4. 再逐步移除普通请求中的隐式同步。

### 阶段 3：作业监控

1. 先提取无 I/O 的标准化、聚合和健康计算。
2. 建立批量查询计划和 Prometheus Adapter。
3. 分离当前作业与历史归档 Repository。
4. 最后迁移 Handler 和包路径。

当前进度（2026-07-28）：

- 已建立 `internal/jobmonitoring.Runner`，定时任务不再调用作业归档 HTTP API。
- `jobmonitoring.Service` 已接管 archive、backfill、accounting 和 cleanup 的任务配置解析、集群遍历与结果汇总。
- 清理保留期策略和清理执行已迁入 `internal/jobmonitoring` 并有独立测试。
- `jobmonitoring.Repository` 已接管当前作业批量读取、最近采样时间查询和归档清理，API 不再实现这些 GORM 查询。
- `ArchiveBatch` 已统一 current、event、history 和采样写入，Repository 保持原有单事务提交与缺失作业终态处理原子性。
- backfill 的历史候选、缺失实时作业、活动作业采样缺口查询及采样批量写入已统一进入 Repository。
- accounting 的 current/history 读取及 history/current/event 写入已进入 Repository，并按单条作业记录原子提交。
- backfill 与 accounting 已通过注入的 `jobmonitoring.PrometheusClient` 执行即时和范围查询，不再直接依赖 HTTP API 包查询函数。
- 主作业监控已分离查询计划构造与执行，归档任务使用注入客户端且不再伪造 Gin HTTP 上下文。
- 主作业监控响应已拆为查询执行、聚合结果标准化、筛选/排序/分页投影三个阶段，阶段边界具备独立回归测试。
- 聚合结果标准化已进一步拆分为候选资格判断、集合字段投影和分阶段规范化，保留变量合并与派生字段之后的必要二次清理。
- 作业条目、汇总和通用记录模型已归入 `internal/jobmonitoring`，API 通过类型别名保持现有 Go 调用点和 JSON 契约兼容。
- 闲置窗口的作业资格筛选、运行态判断、证据模型和健康结果投影已迁入 `internal/jobmonitoring`；API 暂时只负责规则与历史采样的数据库读取。
- 闲置窗口规则读取和历史采样聚合已进入 Repository，领域服务统一处理规则顺序、证据选择和健康结果应用，API 不再包含相关 SQL。
- 作业标准化、节点解析和节点详情共用的集群节点及角色读取已进入 Repository，节点角色映射成为可独立测试的领域投影。
- 实时监控流水线通过 `MonitoringStore` 显式接收节点角色与闲置窗口读取能力，HTTP、变量采集和定时归档不再依赖流水线内部创建的全局数据库访问。
- 活动作业归档读取已进入 `MonitoringStore`，归档记录转换及作业、用户、节点、状态筛选成为独立纯计算阶段；Handler 继续保持归档优先、实时查询回退策略。
- 实时与归档查询已统一使用领域 `QueryRequest`，替代易错的长顺序参数；`JobCurrent` 的持久化基础字段映射已进入 `internal/jobmonitoring`，API 只补充模板相关节点和动态值投影。
- 集群、Prometheus 数据源和作业面板模板绑定的数据库读取已进入 Repository；HTTP 监控和平台变量运行时共享相同的数据源选择查询，配置投影同步与配置解释仍保持原边界。
- 主作业监控已通过统一上下文加载入口一次组装集群、数据源、模板配置和模板状态，并在模板匹配中复用同一 Repository；节点类兼容入口可按需只加载基础上下文。
- 节点解析、节点详情和作业类平台变量已接入完整作业监控上下文，不再二次同步并读取模板；节点健康类变量继续按需使用不含作业模板的基础上下文。
- 定时任务的集群列表读取已进入 Repository，统一上下文加载器也支持复用调用方已注入的 Repository，为 archive、backfill 和 accounting 统一选择规则建立入口。
- 节点详情的资产、平台变量缓存和节点历史快照读取已统一进入 `NodeDetailStore`；API 通过注入的 Repository 组装响应，保留原有缓存优先、Prometheus 查询和归档补值顺序。
- 节点详情的指标处理已拆为查询计划准备、注入客户端并发执行和纯结果投影三个阶段；网络错误继续按原语义跳过，缓存命中仍可阻止对应 Prometheus 查询。
- 节点详情的缓存样本、历史快照和派生字段投影已迁入独立 projection 文件，具备多节点完整性、最新快照优先、缺失输入和链式派生字段测试；Handler 文件仅保留请求编排与节点匹配工具。
- 节点历史快照查询已显式接收 `NotAfter` 截止时间：实时节点详情继续读取最新快照，指定 `observed_at` 的历史详情只允许使用该时刻及之前的归档补值，避免未来数据污染历史响应。
- 节点详情共享的 PromQL 渲染、缓存模式和节点样本匹配已迁入 query-tools 文件；同时修复归一化候选被不区分大小写去重误删的问题，使配置声明的 lowercase/短主机名/端口裁剪组合能够真正完成大小写无关匹配。
- 节点解析与节点详情已通过 `JobNodeSourceStore` 复用同一 Repository；请求未携带节点时，current、history、node history samples 的回退顺序成为可独立测试的显式读取链，不再在辅助函数内创建全局数据库访问。
- API 包暂时作为单集群查询、Prometheus 和 GORM 持久化适配器；下一步按查询计划和 Repository 继续下沉。

### 阶段 4：其余业务域与前端

按变化频率迁移平台变量、监控、资产和身份模块。前端在功能修改涉及对应页面时顺手拆分，不单独进行全量重写。

## 10. 每次迁移的完成标准

一次迁移只有同时满足以下条件才算完成：

- 路由、权限点、请求和响应格式保持兼容，或有明确版本升级说明。
- 数据库迁移可向前执行，不依赖人工修改生产数据。
- 配置文件通过现有诊断和引用检查。
- 领域纯逻辑有单元测试，关键 Handler 有契约测试。
- `go test ./...` 和 `npm run build` 通过。
- 本地 `/health` 正常，关键页面可加载。
- 没有为了兼容长期保留两套业务计算路径。

## 11. 重构时禁止事项

- 禁止一次性移动整个 `internal/api`。
- 禁止在同一次提交中同时重构结构、修改业务算法和调整接口格式。
- 禁止以微服务、消息队列或新基础设施解决包边界问题。
- 禁止覆盖未提交工作区中的现有修改。
- 禁止把部署相关指标名、集群名、阈值和展示文案重新硬编码进代码。

## 12. 提交建议

建议每个迁移单元按以下顺序独立提交：

1. `test: capture current <domain> behavior`
2. `refactor: extract <domain> service without behavior changes`
3. `refactor: inject <domain> dependencies`
4. `refactor: move <domain> into module package`
5. `docs: mark <domain> migration complete`

这样任何阶段都可以单独审查和回退，也便于区分功能缺陷与结构调整。
