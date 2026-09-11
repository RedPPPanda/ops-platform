# 代码与逻辑设计审查记录

> 文档状态：历史归档。问题清单可能已经修复或被后续架构方案取代。

本文记录当前代码实现中与平台设计方向不一致的问题。重点不是生产安全或性能，而是业务语义归属、配置驱动边界、前后端职责划分和后续扩展成本。

当前设计原则见 `DEVELOPMENT_PRINCIPLES.md`：平台提供机制，业务监控内容由配置装配；业务语义应优先落在平台变量，展示位置和布局应落在监控模板。

重要约束：业务内容修正应优先修改 `configs/` 下的默认变量、模板、任务配置文件。不要为了某次数据迁移或本地数据修正新增接口、CLI、启动迁移或硬编码兜底逻辑；这类代码会让平台变成面向单一环境的临时工程，不符合通用平台设计。

## 总体问题

当前实现名义上引入了 `PlatformVariable` 和 `MetricTemplate`，但很多业务语义仍然分散在三处：

- `PlatformVariable`：描述指标、字段、查询、转换、用途。
- `MetricTemplate.config`：保存展示块、查询、列、分页、缓存等展示配置。
- 后端 API 和前端页面：继续硬编码字段、排序、健康状态、汇总卡、格式化、默认阈值和迁移规则。

这导致“配置驱动”只覆盖了一部分。新增 exporter、Slurm 指标、GPFS 指标、节点角色或作业字段时，仍可能需要修改 Go 结构体、聚合代码、前端表格、前端格式化和模板编辑器。

## 主要问题

### 1. 作业监控模型过早固化

`backend/internal/api/job_monitoring.go` 中的 `JobMonitoringSummary`、`JobMonitoringItem`、`JobMonitoringResponse` 把作业明细、汇总项、Top 项、GPU、IO、健康状态等都固化成 Go struct 字段。

问题：

- 作业字段不再只是平台变量，而是后端结构体字段。
- 新增字段需要同时改结构体、聚合动作、排序、汇总、前端展示和格式化。
- 不同集群或不同 exporter 的字段差异难以通过配置表达。

建议方向：

- 作业明细返回稳定的对象身份加变量值集合，例如 `fields` / `values` / `variables`。
- 固定结构体只保留必要元信息：`job_id`、`cluster_id`、`observed_at`、`labels`。
- CPU、内存、GPU、IO、健康状态、时间字段都应作为平台变量或派生变量返回。

### 2. 聚合动作操作后端内部结构体

作业聚合现在通过 `actions` 的 `target` 字符串映射到 `JobMonitoringItem` 的 json tag，再用反射写字段。

当前进展：默认配置中的聚合 action 已增加 `target_variable`，后端也会读取该字段并把它作为参数引用关系识别；`target` 仍作为迁移期执行落点保留。

问题：

- 执行层仍依赖后端内部字段名，不是完整的变量样本执行器。
- target 写错、字段类型不匹配、字段不存在时大多静默跳过。
- `actions` 已开始表达“生成哪个平台变量”，但还没有真正输出统一变量样本。

建议方向：

- 聚合动作输出到统一变量样本或统一属性包，而不是反射写结构体。
- 对 action schema 做保存前校验，明确 `op`、`target_variable`、输入 label、输入 value 类型。
- 执行结果应能追踪：哪个 query、哪个 sample、哪个 action 生成了哪个变量值。

### 3. 同一概念存在多个事实源

作业监控运行配置同时来自数据源 config、监控模板 config、平台变量 config 和后端默认值。

问题：

- 用户不知道应修改数据源、模板还是变量。
- 运行时配置需要多层 merge，行为难以解释。
- 配置缺失时后端 fallback 可能掩盖错误。

建议方向：

- 平台变量负责数据语义、查询、提取、转换和健康规则。
- 监控模板只负责展示位置、顺序、布局、分页和绑定范围。
- 数据源只负责连接和标签映射等接入信息。
- 后端默认值只用于机制默认，不应生成业务语义。

### 4. 业务默认值仍写在代码里

例如作业健康阈值默认 10% / 120%，健康标签“疑似闲置 / 疑似超额 / 正常 / 未知”，申请量说明“来自 Job 级 Slurm 申请 CPU 指标”等仍在 Go 代码和 Vue 页面中。

问题：

- 这些文案、阈值、状态都可能因集群、调度器、团队习惯而不同。
- 修改需要发版，不符合配置驱动。
- 后端和前端各有 fallback，容易不一致。

建议方向：

- 健康状态、阈值、状态标签、状态颜色、说明模板都应由平台变量或模板配置提供。
- 没有配置时应明确返回“未配置”，而不是静默使用业务默认值。

### 5. 作业派生字段系统与平台变量系统重复

作业监控内置了 derived fields，包括表达式、规则、模板渲染和格式化；平台变量也在建设 transform、extract、usage、cache 等生命周期能力。

问题：

- 同时存在两套变量计算机制。
- 作业派生字段不能自然被告警、报表、缓存采样复用。
- 同一个字段的来源链路难以统一展示。

建议方向：

- 将作业派生字段迁移为 `source_type=transform` 或 `source_type=job_monitoring` 的平台变量。
- 后端作业监控只消费变量执行结果，不再维护独立 derived field 引擎。

### 6. 前端作业页理解过多业务语义

`frontend/src/views/Jobs.vue` 中汇总卡、Top tab、列宽、排序字段、特殊列、formatter 和 tooltip 都有大量字段名判断。

问题：

- 页面不是通用渲染器，而是作业领域逻辑的一部分。
- 配置只能控制表格列的一部分，汇总和 Top 仍写死。
- 新增或调整字段需要改前端。

建议方向：

- 作业页应接收后端返回的 `summary_blocks`、`top_blocks`、`table.columns` 和 `display` 元数据。
- 列宽、固定列、formatter、tooltip、排序能力应来自模板或变量展示元数据。
- 前端只根据类型渲染，不根据字段名判断业务含义。

### 7. 监控表格结果在前端拼装

`frontend/src/views/Monitoring.vue` 在前端把 Prometheus instant query samples 合并成表格行，并在前端执行 computed columns、状态格式化、单位格式化。

问题：

- 表格结果不能被告警、报表、缓存采样复用。
- 前端承担了数据建模和聚合职责。
- `computed` 目前只支持少量逻辑，后续会继续膨胀。

建议方向：

- 表格 block 应由后端按模板和变量返回结构化 rows。
- 计算列、状态映射、单位格式化应由变量或模板 schema 声明。
- 前端只负责展示 rows 和 columns。

### 8. 状态判断依赖字段名和中文标题

节点健康和监控表格中存在通过 `key === "up"`、`title === "在线"`、`unit === "B/s"` 等方式判断语义的逻辑。

问题：

- 字段名、中文标题、单位变化都会影响展示行为。
- 不同语言或不同命名习惯下会失效。
- 语义被隐藏在页面代码中。

建议方向：

- 状态列应显式配置 `value_type=bool/enum`、`semantic=status` 或 `status_mapping`。
- 单位和 formatter 只作为展示元数据，不应用来推断业务含义。

### 9. 模板编辑器仍以 JSON/PromQL 为中心

监控模板编辑器虽然提供了可视化表单，但表格查询、列配置、选择器等仍大量通过 JSON textarea 维护。新增 block 时还会生成 `metric_name{site="$cluster"}` 这类示例 PromQL。

问题：

- 普通用户仍需要理解内部字段和 JSON 结构。
- 可视化编辑器只是 JSON 包装层，不是真正的生命周期建模。
- 模板仍可能直接持有业务查询，而不是引用平台变量。

建议方向：

- 模板 block 默认选择平台变量，而不是手写 PromQL。
- 表格 block 应通过变量集合、row identity、列选择、排序分页等表单配置。
- JSON 只作为高级导入导出和调试能力。

### 10. 平台变量页面前端硬编码生命周期规则

`frontend/src/views/PlatformVariables.vue` 根据 `source_type`、`display_section` 推断生命周期类型，并在前端维护默认 usage section、subject type、subject key、formatter 选项等规则。

问题：

- 新增变量类型需要改前端。
- 前端和后端可能对同一 source type 的解释不一致。
- 生命周期 schema 没有集中管理。

建议方向：

- 后端提供变量类型 schema，例如 source 类型、字段定义、默认值、校验规则、可选 usage。
- 前端按 schema 渲染表单，不维护业务规则。
- 保存前由后端统一校验并返回结构化错误。

### 10.1 变量来源概念混入了业务域和使用场景

用户反馈：当前变量页面中 `source_type=job_monitoring`、`node_health`、`monitoring_table`、`datasource`、`scheduler` 等来源类型很难理解。由于所有监控数据最终都来自 Prometheus，真正的数据来源不应有这么多类。

问题：

- `source_type` 同时承载了数据来源、业务对象、使用场景和内部实现方式。
- “作业监控”“节点健康”不是数据来源，而是变量的使用场景或对象域。
- 用户无法判断自己是在创建 Prometheus 查询变量、基于已有变量的计算变量，还是在配置某个页面。

建议方向：

- 将变量真实来源收敛为两类：`prometheus` 查询变量、`variable` 派生/聚合/转换变量。
- 将 `job`、`node`、`cluster`、`gpu`、`filesystem` 等作为 `subject_type` 或对象域。
- 将 `job_monitoring`、`node_health`、`monitoring_table`、`alert` 等作为 usage / view / template 引用关系，不再作为 source type。
- 平台变量页面按“Prometheus 查询变量”和“基于变量的变量”组织创建流程；聚合、汇总、映射、健康判断都属于后一类。

### 11. 启动迁移承担过多业务逻辑

原实现中，`backend/internal/database/database.go` 启动时会自动归一化平台变量和监控模板，并按 query、title、kind 等规则匹配变量和旧模板。

问题：

- 每次启动都可能悄悄修改业务配置。
- 迁移逻辑和运行时代码混在一起。
- 缺少迁移版本、迁移报告和回滚手段。

建议方向：

- 将此类逻辑改为一次性 migration 或命令行工具。
- 迁移前后输出报告：修改了哪些模板、哪些字段、哪些匹配失败。
- 启动流程只做必要 schema 初始化，不做业务语义迁移。

当前处理：

- 服务启动已移除平台变量和监控模板业务配置自动迁移。
- 平台参数来源模型已写入 `configs/platform-variables/variable-patches.json`，但不会在启动时自动写库；需要显式导入或用户创建。
- 新模型只保留 `source_type=prometheus|variable`，业务域和使用场景进入 `config.subject_type` / `config.usage`。

### 12. 配置缺少统一 schema 和强校验

多处代码直接读取 `config["field"]`、`config["kind"]`、`config["actions"]`、`display_section`。配置错误时通常跳过或 fallback。

问题：

- 配置保存成功不代表运行有效。
- 错误很晚才在页面表现为无数据。
- 不同模块各自解析 config，规则分散。

建议方向：

- 为平台变量、监控模板 block、作业聚合 action、派生变量、表格列定义 versioned schema。
- 保存时校验，不合法配置不能入库。
- 诊断接口应能返回“配置错误、查询错误、无数据、字段映射错误”的明确分类。

## 建议整改顺序

1. 先统一作业监控语义模型：把 `JobMonitoringItem` 固定字段逐步迁移为变量结果集。
2. 将作业健康、CPU 使用率、申请量说明、Top、Summary 改为平台变量或模板配置。
3. 后端提供通用 block/variable 执行器，前端监控表格不再直接拼 Prometheus samples。
4. 平台变量和监控模板增加 schema/version/validator。
5. 将启动时业务迁移拆成显式 migration/tool。
6. 前端页面从“字段名驱动”改为“schema 元数据驱动”。

## 目标状态

理想状态下：

- 平台变量定义“这个数据是什么、从哪里来、如何提取、如何转换、如何缓存、如何告警”。
- 监控模板定义“哪些变量在哪里展示、顺序、布局、分页、绑定范围”。
- 后端执行器只按 schema 执行变量和模板，不内置具体业务字段。
- 前端只按后端返回的 schema 和结果渲染，不根据字段名、中文标题或单位推断业务语义。
