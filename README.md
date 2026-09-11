# Ops Platform

运维管理平台，用于统一管理多集群资产、只读状态采集、权限审计、数据源接入和后续 Slurm / GPFS / Kubernetes 等运维对象。

> 平台监控和数据读取默认保持只读；通知、工作流及治理动作仅在显式配置、权限和审计边界内执行，不提供隐式远端写操作。

> 开发总原则见 [DEVELOPMENT_PRINCIPLES.md](DEVELOPMENT_PRINCIPLES.md)：框架提供机制，业务内容由配置装配，尽可能减少硬编码。

> 文档总目录见 [docs/README.md](docs/README.md)。模块边界、数据所有权和渐进重构规则见 [架构演进指南](docs/architecture/architecture-evolution.md)。架构调整必须保持接口兼容，并通过后端测试和前端构建基线。

> 部署机更新流程和 `/ops/` 前缀注意事项见 [部署机运维说明](docs/operations/deployment-ops.md)。生产前端必须使用 `VITE_BASE=/ops/` 构建，否则 `9094/ops/*` 入口会加载到错误的 `/assets/*` 路径。

---

# 0. 当前工程状态

## 已有能力

- Go + Gin 后端，Vue 3 + TypeScript + Vite 前端
- PostgreSQL / Redis 初始化和 GORM 自动迁移
- 初始化管理员账号：`admin`；密码优先读取 `BOOTSTRAP_ADMIN_PASSWORD`，未配置时后端会在首次初始化时生成一次性强密码并打印到启动日志，首次登录后必须修改。
- JWT 登录认证和入口隔离：
  - 用户入口：`/login`
  - 管理入口：`/admin/login`
  - 默认根路径进入用户侧
- 角色权限、通配权限和审计日志
- 管理侧页面：
  - 仪表盘
  - 资产管理
  - 数据源
  - 监控模板
  - 权限与安全
  - 用户
  - 审计日志
  - 缓存观测
- 用户侧独立首页
- 集群与节点资产管理
- 集群详情和节点详情
- 节点列表分页、筛选、按主机名/集群/角色/状态排序
- Prometheus 数据源管理：
  - 多集群绑定
  - 连通性检查
  - 通过 SSH 隧道或本地地址访问汇总 Prometheus
- 指标配置 `MetricProfile`：
  - 从数据源中拆出 Prometheus / exporter 解析规则
  - 支持全局、集群、节点范围绑定
  - 支持优先级、启用状态、自定义标签映射、状态时效和 PromQL 面板模板
- 监控模板 `MetricTemplate`：
  - 独立管理监控展示配置，当前承载集群监控、节点健康、节点详情、GPU、硬件、GPFS、作业等监控视图
  - 面板模板统一使用 `blocks` 配置，支持 `line_chart` 趋势图和 `table` 列表块；表格块可配置 `page_size/page_sizes` 控制默认分页和可选分页；历史库中的旧 `panels/trends` 仅通过启动迁移一次性转为 `blocks`
  - 支持全局、集群、角色、节点、标签选择器绑定
  - 节点健康列表使用 `node_health_table.columns` 配置动态列，节点详情使用 `node_panel.blocks` 配置摘要指标
  - 支持从 `configs/monitoring-templates/*.json` 导入集群专用模板，例如 `unified_exporter.json`
  - 模板编辑页支持 blocks 可视化维护，日常新增折线图和表格块不需要直接编辑整段 JSON
- Prometheus 状态同步到 Redis：
  - `ops:cluster:summary:{cluster_id}`
  - `ops:cluster:metrics:{cluster_id}`
  - `ops:node:status:{node_id}`
  - `ops:node:metrics:{node_id}`
- Prometheus 节点发现导入：
  - 按 `cluster_id + hostname` 去重
  - 多 exporter 信息记录到节点 `metadata.exporters/jobs/instances`
- 节点详情指标面板：
  - 优先根据 `MetricTemplate node_panel.blocks` 查询 Prometheus
  - 当前已验证在线状态、CPU 使用率、内存使用率
- 节点列表显示模板：
  - 根据 `MetricTemplate node_health_table.columns` 配置 PromQL 列
  - 按当前页节点批量查询并回填，支持不同集群/节点类型展示不同指标
- 集群详情运行概览：
  - 当前仍读取数据源 MetricProfile 的集群摘要配置，后续迁移到监控模板
  - 当前已验证 Exporter 目标、在线目标、CPU 平均使用率、内存平均使用率
- 监控页：
  - 支持 Prometheus `query_range` 时序查询
  - 拆分为集群监控和节点监控
  - 顶部下拉选择集群，不再使用左侧集群表占用主内容空间
  - 集群监控展示内容由绑定的监控模板 `blocks` 决定，不再在前端硬编码 GPFS Storage Pool、物理盘等表格
  - GPFS 等表格块使用 instant query 缓存，前端限制表格查询并发；模板块可配置 `page_size/page_sizes`、`cache_enabled`、`cache_mode`、`cache_ttl_seconds`、`stale_ttl_seconds`，支持分页展示、优先读 Redis 并后台刷新
  - 节点健康以分页列表展示，优先复用 `MetricTemplate node_health_table`
  - 查询通过集群或节点绑定的 MetricProfile 自动选择 Prometheus 数据源
  - 折线图支持图例、最小/最大值和鼠标 hover 查看具体时间点
- 缓存观测：
  - 只读展示 `ops:*` 缓存键、用途、TTL、大小和脱敏预览
  - 接口需要 JWT 和 `system_read_cache` 权限
- 调度任务：
  - 后台周期执行 Prometheus 状态同步和监控缓存预热
  - 支持任务列表、启停、周期调整和手动执行
- 作业监控：
  - 支持基于 `cluster_ext_slurm_*`、`node_ext_slurm_*` 和 `hpc_job_*` Prometheus 指标展示当前 Job 级 CPU、内存、IO 读写和进程数
  - 运行 Job 优先按 Slurm Job 信息指标的 `job_id` 去重，节点侧指标用于补充实际进程、节点、程序和资源消耗
  - 实际 CPU 使用按进程级 `rate(node_ext_slurm_job_process_cpu_seconds_total[5m])` 计算，可理解为 CPU 使用核数；作业内存优先使用 `node_ext_slurm_job_cgroup_memory_current_bytes`，缺失时回退到 RSS 汇总
  - 申请 CPU、内存和 GPU 只使用 Job 级 Slurm 申请量指标，不再使用用户平均值估算
  - 内存申请量缺失时显示为未设置，不计算内存申请使用率
  - 支持 Job GPU 申请数、GPU 利用率、GPU 显存、GPU 进程和 GPU UUID 展示，GPU 数据来自 `node_ext_slurm_job_gpu_*`、`node_ext_gpu_utilization_ratio` 与 `node_ext_gpu_process_memory_used_bytes`
  - 支持集群、用户、节点筛选和 CPU/内存/IO/GPU TOP5，并按 `job_panel.config.job_monitoring` 阈值标记疑似闲置/超额运行 Job；默认实际 CPU 低于申请核数 10% 标记为疑似闲置，超过 120% 标记为疑似超额
  - 监控模板页提供“作业监控配置”，可维护作业健康阈值、是否显示内存未限制、作业明细列显示与列名
  - 作业明细使用后端全量排序和分页，长节点列表、程序、节点类型、GPU 标识会在表格内截断并通过悬浮提示查看完整值
  - 当前已验证瀚海22，瀚海25 未采集 `hpc_job_*` 时显示为空数据
- 仪表盘：
  - 读取真实集群数、节点数和节点状态分布
  - 不再展示人工登记的 CPU / 内存 / GPU 容量
- Docker Compose 启动 PostgreSQL 和 Redis

集群属于部署环境资产，不由后端代码内置。新环境启动后应通过“资产管理”创建集群，再配置数据源和监控模板绑定；升级已有环境不会删除或修改数据库中的现有集群。

## 本地开发

推荐使用一键脚本启动本地开发环境：

```bash
cp backend/.env.example backend/.env  # 首次启动时执行，已有 .env 不要覆盖
./scripts/dev.sh start
./scripts/dev.sh status
```

默认访问：

- 前端：http://127.0.0.1:5173
- 后端：http://127.0.0.1:8080
- 健康检查：http://127.0.0.1:8080/health
- 开发邮箱模拟接口：http://127.0.0.1:38080/portal/api/email_by_account

`./scripts/dev.sh start` 还会启动位于相邻目录 `../jiekou` 的本地邮箱模拟接口。
该接口仅监听回环地址，任何账号都会返回测试邮箱 `jiahao@runyuchina.com`；仅供开发机验证
作业健康邮件流水线，不能部署到生产环境。可通过 `EMAIL_MOCK_DIR`、`EMAIL_MOCK_PORT` 或
`EMAIL_MOCK_URL` 覆盖默认位置、端口和健康检查地址。

本地后端重启、重新编译、transient systemd service、Redis 清缓存和排错步骤见
[Local Development Operations](docs/operations/local-dev-operations.md)。修改后端代码后不要只改
`.run/backend.pid` 或手动 `nohup`；应确认 `ss -ltnp` 中 `:8080` 的实际监听进程。

## 近期开发顺序

1. 已完成：开发基线、登录认证、管理/用户入口隔离
2. 已完成：用户、角色、通配权限、审计日志
3. 已完成：集群/节点资产管理、详情页、分页筛选排序
4. 已完成：Prometheus 数据源、指标配置、连通性检查
5. 已完成：Prometheus 集群状态同步、节点发现导入、Redis 状态缓存
6. 已完成：节点详情读取监控模板指标面板并展示当前摘要
7. 已完成：集群详情读取 Prometheus 状态摘要并展示运行概览
8. 已完成：Redis 缓存观测页
9. 已完成：节点列表显示模板迁移到 `node_health_table.columns`
10. 已完成：告警规则配置和告警事件闭环
11. 已完成：监控页 Prometheus 时序查询和系统资源趋势图
12. 已完成：监控模板与节点健康列表模板绑定
13. 已完成：后台调度任务框架、Prometheus 状态同步和监控缓存预热
14. 已完成：监控面板模板切换为 `blocks` 展示块模式，支持配置驱动的折线图和表格
15. 已完成：监控模板编辑页支持 blocks 可视化维护
16. 进行中：异常节点 Top N、exporter 异常分析、Slurm/GPFS 查询、用户侧资源/作业查询

## 资产与数据源设计

平台侧的集群和节点是资产主数据，Prometheus 是外部指标采集源。定时任务通过重叠窗口把规范化当前值、生命周期、事件和采样写入 PostgreSQL，Redis 只缓存数据库响应。普通用户页面不应在缓存未命中时同步回退 Prometheus；数据过期时应显示陈旧状态和最后观测时间。

现行数据链路见 [数据库读模型迁移](docs/migrations/database-read-model-migration-2026-09.md)。旧的页面直查 Prometheus 设计仅保留为[历史迁移基线](docs/archive/design-baselines/asset-prometheus-design.md)。

## 当前 Prometheus 接入方式

- 数据源只负责连接信息，例如 `http://127.0.0.1:19090`。
- 兼容指标配置是历史保留能力，前端入口已隐藏；新监控展示配置应落在监控模板中。
- 监控模板负责可复用展示配置，集群监控、节点健康、节点详情和 GPFS 表格都应优先读取模板绑定。
- 多集群汇总 Prometheus 场景下，一个数据源可以绑定多个集群。
- 当前开发环境已验证汇总 Prometheus：
  - `hanhai22`
  - `hanhai25`
- 节点发现会把同一主机的多个 exporter 聚合为一个节点，避免重复资产。

## 下一步技术重点

- 按 `blocks` 模式继续补齐 `node_ext`、`cluster_ext_slurm`、`cluster_ext_gpfs_api` 的可复用模板。
- 在集群详情页展示异常节点 Top N 和 exporter 异常。
- 完善作业调度监控，把 `hpc_job_*` 当前作业指标与 Slurm 队列/排队时间/分区信息合并展示。
- 扩展定时同步任务，把告警评估、节点发现和后续 Slurm/GPFS 只读查询接入统一调度。
- 增加 node_exporter textfile 用户采集脚本，用于活跃用户、长期未登录用户和用户侧资源视图。
- 审计留存策略：数据库保留周期、是否需要归档到对象存储或日志系统。
- Slurm/GPFS 接入方式：优先只读查询，避免平台直接具备集群管理节点命令执行能力。

## 用户监控采集建议

用户登录和账号状态不建议由平台登录节点执行命令获取。推荐在登录节点使用 `node_exporter` textfile collector 暴露只读指标，再由 Prometheus 汇总：

```text
hpc_user_login_session_active{cluster="hanhai22",node="login01",user="alice"} 1
hpc_user_last_login_timestamp_seconds{cluster="hanhai22",user="alice"} 1716000000
hpc_user_zombie_processes{cluster="hanhai22",node="login01",user="alice"} 0
hpc_user_account_locked{cluster="hanhai22",user="alice"} 0
```

采集脚本建议 5 到 15 分钟执行一次，写入临时文件后原子替换 `.prom` 文件。平台只查询 Prometheus，不直接登录节点。

## 权限命名规范

当前权限点采用 `资源_动作_范围` 格式，例如：

- `user_read_list`
- `role_read_list`
- `audit_read_log`
- `job_read_self`

角色授权支持通配：

- `user_read_*`：允许用户模块的只读类权限
- `user_*`：允许用户模块下全部权限
- `*` 或 `ALL`：允许全部权限

接口应声明最小权限点，角色再通过精确权限或通配权限覆盖。当前安全基线仍为只读平台，不开放集群命令执行。

---

# 1. 项目目标

本项目目标是建设一个面向服务器集群 / HPC / 私有云环境的统一运维管理平台，提供以下能力：

- 集群与节点资产管理
- 批量命令执行
- SSH / pdsh 任务封装
- Slurm 作业查询与管理
- GPFS / IBM Storage Scale 状态与配额管理
- Prometheus 告警接入
- 操作审计
- 用户与权限管理
- WebSocket 实时任务输出
- 报表导出
- Kubernetes 资源管理
- 自动化巡检与修复
- 日志与告警统一中心
- 多集群统一管理
- AI 运维分析能力

---

# 2. 总体技术架构

```text
Browser
    │
    │ HTTP / HTTPS / WebSocket
    ▼
Caddy / Nginx
    │
    ▼
Vue3 Frontend
    │
    ▼
Go Backend API
    │
    ├── PostgreSQL
    ├── Redis
    ├── Prometheus
    ├── Alertmanager
    ├── Slurm
    ├── GPFS
    ├── Kubernetes API
    ├── Loki / OpenSearch
    ├── SSH / pdsh
    ├── Python Plugin Runtime
    └── Go Agent
```

---

# 3. 技术栈设计

## 3.1 前端

### 技术选型

- Vue 3
- TypeScript
- Vite
- Element Plus
- Pinia
- Vue Router
- Axios
- ECharts
- xterm.js

### 前端职责

- 登录认证
- 资产管理页面
- 批量命令执行页面
- WebSocket 实时输出
- 告警展示
- 监控图表
- Slurm 作业管理
- GPFS 配额展示
- 用户与权限管理
- 审计日志展示
- Web SSH 页面

### 目录建议

```text
frontend/
├── src/
│   ├── api/
│   ├── assets/
│   ├── components/
│   ├── layouts/
│   ├── router/
│   ├── stores/
│   ├── views/
│   ├── styles/
│   └── main.ts
├── public/
├── package.json
└── vite.config.ts
```

---

## 3.2 后端

### 技术选型

- Golang 1.24+
- Gin / Echo
- GORM / SQLX
- Casbin
- JWT
- Redis
- WebSocket
- gRPC
- Prometheus SDK
- SSH Client

### 后端职责

- REST API
- WebSocket 实时通信
- JWT 认证
- RBAC 权限控制
- SSH / Slurm / GPFS 调用
- Agent 通信
- Prometheus 指标聚合
- 告警接收
- 审计日志记录
- 任务调度
- 配置中心

### 目录建议

```text
backend/
├── cmd/
├── internal/
│   ├── api/
│   ├── auth/
│   ├── config/
│   ├── database/
│   ├── middleware/
│   ├── models/
│   ├── modules/
│   ├── services/
│   ├── websocket/
│   ├── scheduler/
│   ├── agent/
│   └── utils/
├── pkg/
├── scripts/
├── go.mod
└── main.go
```

---

## 3.3 Python 插件层

### 用途

- GPFS 运维脚本
- Slurm 分析脚本
- AI 运维分析
- 日志分析
- 临时运维工具
- 历史脚本兼容

### 技术方案

- Python 3.12
- FastAPI（可选）
- Celery（可选）

---

## 3.4 Agent 设计

### 技术方案

- Golang
- gRPC / HTTP
- WebSocket
- Prometheus Exporter

### Agent 职责

- 节点资源采集
- GPU 信息采集
- Slurm 状态采集
- 日志采集
- 命令执行
- 文件分发
- 自动化修复
- 心跳上报

### Agent 特性

- 单二进制部署
- 低资源占用
- 自动重连
- 支持离线缓存
- 支持批量升级

---

## 3.5 数据库

### 技术选型

- PostgreSQL 16

### 存储内容

- 用户信息
- 角色权限
- 集群信息
- 节点资产
- 节点标签
- 执行任务
- 执行日志
- 审计日志
- 告警事件
- 巡检记录
- 系统配置

### 推荐核心表

```text
users
roles
permissions
clusters
nodes
node_tags
jobs
job_logs
alerts
audit_logs
slurm_jobs
gpfs_quotas
system_configs
```

---

## 3.6 缓存与队列

### 技术选型

- Redis

### 用途

- Session 缓存
- WebSocket 状态
- 任务队列
- 分布式锁
- 限流
- 实时任务状态

---

## 3.7 监控系统

### 技术选型

- Prometheus
- Grafana
- Alertmanager

### 监控内容

- 节点资源
- GPU 使用率
- Slurm 状态
- GPFS 状态
- API 服务状态
- Redis/PostgreSQL 状态

---

## 3.8 日志系统

### 当前推荐

- Loki

### 后期可选

- OpenSearch

### 日志内容

- 系统日志
- 审计日志
- SSH 执行日志
- Agent 日志
- API 日志

---

## 3.9 权限系统

### 技术方案

- JWT
- RBAC
- Casbin

### 角色建议

- Super Admin
- Cluster Admin
- Operator
- Auditor
- Readonly User

### 权限维度

- 菜单权限
- API 权限
- 集群权限
- 节点权限
- 命令执行权限
- 高危操作权限

---

## 3.10 SSH 与集群控制

### 当前阶段

- SSH
- pdsh

### 后期扩展

- Ansible（可选）

### 支持功能

- 批量命令
- 文件分发
- 日志采集
- 自动化修复
- 节点巡检
- 配置同步

---

# 4. 核心功能模块

## 4.1 资产管理

### 功能

- 节点列表
- IP 管理
- 节点角色
- GPU 信息
- CPU / 内存信息
- 系统版本
- 网络信息
- 标签管理

---

## 4.2 批量命令执行

### 功能

- 节点选择
- 实时输出
- 并发控制
- 超时控制
- 命令模板
- 高危命令拦截
- 审计日志

---

## 4.3 Slurm 管理

### 功能

- 节点状态
- 分区状态
- 作业查询
- 作业取消
- sacct 查询
- 用户资源统计
- GPU 使用情况

---

## 4.4 GPFS 管理

### 功能

- 节点状态
- 文件系统状态
- 配额查询
- Fileset 查询
- License 查询
- 挂载检查

---

## 4.5 Kubernetes 管理

### 功能

- Node 查询
- Pod 查询
- Namespace 管理
- Deployment 管理
- 日志查看
- Event 查询

---

## 4.6 告警中心

### 功能

- 告警列表
- 告警确认
- 告警恢复
- 告警静默
- 告警等级
- 告警统计

---

## 4.7 审计系统

### 记录内容

- 登录行为
- 命令执行
- 权限变更
- 节点变更
- 配置修改
- 告警处理

---

## 4.8 报表系统

### 支持报表

- 节点资源报表
- Slurm 作业报表
- GPFS 配额报表
- GPU 使用率报表
- 告警统计报表

---

# 5. 部署架构

## 5.1 开发环境

### 环境

- Ubuntu 24.04 LTS
- 4C8G
- Docker Compose

### 运行方式

```text
Vue Dev Server
Go Backend Dev Server
PostgreSQL Container
Redis Container
Prometheus Container
Grafana Container
Loki Container
```

---

## 5.2 生产环境

### 初期

- Docker Compose
- Caddy / Nginx
- 单 PostgreSQL
- 单 Redis

### 后期

- Kubernetes
- 多实例 Go Backend
- Redis 队列
- Go Worker 横向扩展
- PostgreSQL 主从

---

# 6. 推荐目录结构

```text
ops-platform/
├── backend/
├── frontend/
├── agent/
├── deploy/
├── scripts/
├── docs/
├── monitoring/
├── logs/
├── tools/
├── README.md
└── .gitignore
```

---

# 7. 开发计划

# 第一阶段：基础框架

预计：1~2 周

## 目标

- 初始化 GitHub 仓库
- 初始化 Vue3
- 初始化 Go Backend
- 接入 PostgreSQL
- 接入 Redis
- 登录认证
- RBAC 基础权限

## 输出

- 登录页面
- 用户表
- JWT 登录接口
- 基础后台框架

---

# 第二阶段：资产管理

预计：1~2 周

## 目标

- 节点资产表
- 节点标签
- 集群管理
- 节点搜索
- 节点状态同步

## 输出

- 节点列表页面
- 节点详情页面
- 节点 API

---

# 第三阶段：命令执行系统

预计：2~3 周

## 目标

- SSH 执行
- pdsh 批量执行
- WebSocket 实时输出
- 审计日志

## 输出

- 批量执行页面
- 实时输出窗口
- 历史任务页面

---

# 第四阶段：HPC 集成

预计：2~4 周

## 目标

- Slurm 接入
- GPFS 接入
- GPU 资源统计

## 输出

- Slurm 作业页面
- GPFS 配额页面
- GPU 使用率页面

---

# 第五阶段：监控与告警

预计：1~2 周

## 目标

- Prometheus API
- Alertmanager Webhook
- 告警中心

## 输出

- 告警列表
- 告警统计
- 告警确认

---

# 第六阶段：平台完善

预计：长期

## 目标

- Kubernetes 集成
- Loki / OpenSearch 集成
- 自动化修复
- 多集群统一管理
- 工单系统
- AI 运维分析

---

# 8. 当前推荐开发环境

## 系统

- Ubuntu 24.04 LTS

## IDE

- VS Code Remote SSH

## 开发方式

```text
Windows/macOS/Linux
        │
        ▼
VS Code Remote SSH
        │
        ▼
Ubuntu 开发服务器
```

## 推荐软件

- Docker
- Docker Compose
- Git
- Node.js 22 LTS
- Golang 1.24+
- Python 3.12

---
