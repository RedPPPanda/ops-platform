# 文档目录

本目录按“用途”和“有效状态”分类。查阅设计或执行操作时，应先确认文档状态，不要把阶段记录、对外稿件或历史方案当成当前规范。

## 当前有效文档

### 架构与产品语义

- [架构演进指南](architecture/architecture-evolution.md)：模块边界、数据所有权和渐进重构规则。
- [平台参数](architecture/platform-parameters.md)：平台参数的现行产品与配置语义。
- [自动化流水线设计](architecture/automation-workflow-design.md)：工作流执行模型与边界。
- [消息中心设计](architecture/message-center-design.md)：站内消息和用户任务通知模型。

### 正在进行的迁移

- [数据库读模型迁移](migrations/database-read-model-migration-2026-09.md)：当前数据链路、保存层级、完整性规则和发布门槛。
- [作业监控字段迁移清单](migrations/job-monitoring-field-migration-inventory.md)：字段来源、消费者和兼容边界核对表。

### 最新验收与审计

- [平台数据一致性审计（2026-09-09）](releases/2026-09/platform-data-consistency-audit-2026-09-09.md)：开发机全平台数据链路、告警、存储和重复消费检查。

### 运维手册

- [部署机运维说明](operations/deployment-ops.md)：现有部署机升级、`/ops/` 前缀和维护注意事项。
- [一体化部署指南](operations/binary-deployment.md)：通用二进制发布包的安装说明。
- [开发机运维说明](operations/local-dev-operations.md)：本地服务、构建、重启和排错。
- [存储采集器说明](operations/node-exporter-storage-collectors.md)：node_exporter 存储采集参考。

### 功能说明

- [登录节点资源治理页面](features/login-node-governance-page.md)：当前页面口径和数据库读模型。

## 非规范性材料

- `releases/`：某次候选版本、验收、审计和发布方案的阶段记录。机器状态、数据量和测试结果均不能直接作为当前事实复用。
- `reports/analysis/`：内部数据分析和口径复盘，可能包含不适合直接公开的明细。
- `reports/public/`：经过筛选的对外新闻稿和网页稿，不定义平台技术行为。
- `archive/`：已失效或已被替代的设计、审查和迁移记录，仅用于追溯历史背景。

## 维护规则

1. 当前架构、运维和功能说明分别放入 `architecture/`、`operations/` 和 `features/`。
2. 有明确完成条件的进行中改造放入 `migrations/`，完成后移入对应的 `releases/YYYY-MM/` 或 `archive/`。
3. 时间点审计、验收、复盘和发布计划必须带日期，并放入 `releases/YYYY-MM/`。
4. 已失效文档不得留在根目录冒充现行规范；归档时在标题下增加“文档状态”说明。
5. 对外材料与技术文档分开保存，稿件中的统计结果不得当作长期运行基线。
6. 移动文档时必须同步修复仓库入口、脚本和文档内部链接。
