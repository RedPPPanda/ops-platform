# Platform Variables

平台变量是平台内部统一复用的数据语义层。它不等同于一条 Prometheus 指标，也不等同于某个页面字段；它描述“这个数据在平台里代表什么、从哪里来、如何提取或转换、如何被引用、如何缓存和告警”。

## 目标模型

平台变量必须按完整生命周期管理，而不是把内部 JSON 暴露给用户填写。

普通用户的交互应该围绕这些问题：

1. 这个变量是什么？
2. 它属于哪个对象？例如集群、节点、作业、GPU、文件系统。
3. 它从哪里来？例如 PromQL、其他变量、聚合结果、转换规则、API。
4. 怎么从示例样本里提取对象主键、变量值和维度？
5. 是否需要过滤、聚合、计算或条件转换？
6. 它会被哪些地方引用？例如监控模板、作业明细、节点健康、告警、报表。
7. 采样和缓存策略是什么？

JSON/YAML 是这个生命周期配置的高级落盘格式，用于导入、导出、审查、迁移和调试；它不应该是普通用户创建变量时必须理解的主要界面。

## 生命周期结构

一个完整变量应能表达以下层次：

```yaml
key: job.id
name: Job ID
value_type: string
scope_type: job

identity:
  subject_type: job
  subject_key: labels.job_id

source:
  type: promql
  query: cluster_ext_slurm_job_info{site="$cluster"}

extract:
  value: labels.job_id
  timestamp: sample.timestamp
  dimensions:
    cluster: labels.site
    user: labels.user
    state: labels.state

transform:
  type: none

usage:
  job_table:
    enabled: true
    order: 1
  alert_group_by:
    enabled: true

display:
  formatter: text

cache:
  refresh_seconds: 60
  retention_seconds: 604800
```

这类结构可以最终存成 JSON 或 YAML，但前端应该通过向导、表单、样本预览和映射器来生成它。

## 当前实现状态

当前代码仍处于迁移阶段，数据库字段和配置文件还使用较扁平的结构：

- 主配置文件：`configs/platform-variables/variable-patches.json`
- 数据库表：`platform_variables`
- 启动归一化入口：`normalizePlatformVariableConfigs`
- 当前主要字段：`key`、`name`、`source_type`、`value_type`、`scope_type`、`unit`、`managed_by`、`category`、`visibility`、`editable`、`config`

这些字段目前可以承载生命周期信息，但不应被视为最终产品交互模型。后续开发应逐步把 `config` 中的内部字段迁到清晰的生命周期概念。

## 当前变量如何生成

当前流程：

1. `configs/platform-variables/variable-patches.json` 显式声明平台变量。
2. 后端启动时 `normalizePlatformVariableConfigs` 将配置同步到 `platform_variables` 表。
3. 页面、监控模板、作业监控、告警和后台任务通过变量 key/id 引用变量。
4. 预览或后台采样根据 `source_type` 和 `config` 执行查询、提取、转换。
5. 采样结果写入 `platform_variable_samples`，后续可供告警、报表、缓存和页面复用。

变量不是从 Prometheus 自动全量扫描出来的。Prometheus 样本结构是标准的，但业务语义不是标准的；平台必须通过配置知道哪个 label 是节点、哪个 label 是作业、哪个值是业务变量、哪些样本需要合并。

## 来源类型

### PromQL 来源

用于从 Prometheus 样本生成变量。

生命周期含义：

- `source`: PromQL 查询和上下文变量。
- `extract`: 从返回样本的 labels/value/timestamp 中提取对象、维度和值。
- `identity`: 这个样本属于哪个平台对象。

当前实现字段：

```json
{
  "query": "avg by (site) (node_ext_node_cpu_usage_ratio{site=\"$cluster\"} * 100)",
  "extract_rule": {
    "subject_type": "cluster",
    "subject_key": "{{labels.site|or:$cluster}}",
    "value": "{{value}}",
    "labels": {
      "site": "{{labels.site}}"
    }
  }
}
```

### 变量转换来源

用于从已有平台变量样本生成新变量。

生命周期含义：

- `relations`: 依赖哪些输入变量。
- `transform`: 如何过滤、聚合、计算或条件输出。
- `identity`: 输出变量继承或重新定义对象身份。

### 作业监控来源

当前作业监控仍有迁移期结构。它包括：

- 查询变量：从 PromQL 拉取作业相关样本。
- 聚合规则变量：说明某类样本如何写入作业对象。
- 字段变量：说明某个作业对象字段如何作为变量被展示或引用。
- 派生变量：从作业对象或其他变量计算新值，例如 CPU 利用率、健康状态、健康说明。

以 `job.id` 为例，它最终不应只是一个 `job_table` 显示字段。它应该表达：

- 变量语义：作业 ID。
- 对象身份：这个变量属于 `job`，对象主键来自 `job_id`。
- 来源：可以来自 PromQL 样本 label，也可以来自某个作业信息聚合对象。
- 提取：值来自 `labels.job_id` 或聚合对象字段 `job_id`。
- 引用：作业明细表、告警分组、派生变量都可以引用 `job.id`。

当前迁移期配置可能仍类似：

```json
{
  "display_enabled": true,
  "display_order": 1,
  "display_section": "job_table",
  "field": "job_id",
  "formatter": ""
}
```

这只能说明“它怎么在作业表显示”，不能完整说明“它怎么产生、属于谁、被谁引用”。后续需要把这类配置升级成生命周期配置。

### 节点健康和监控模板来源

节点健康和监控模板应只引用变量，而不是维护自己的业务查询。

- 节点健康列引用变量 key，由变量提供查询、单位、标题、缓存策略和提取方式。
- 监控模板 block 引用变量 key，由模板决定展示结构，由变量决定业务语义。

## 前端交互原则

平台变量页面最终应提供这些能力：

- 创建变量时选择来源类型，而不是先写 JSON。
- 修改变量时必须先把已有配置反解析回生命周期模型，再通过同一套来源、提取、转换、用途和缓存表单保存。
- 对 PromQL 来源先执行预览，展示 labels、value、timestamp。
- 用户从示例样本中选择 subject、value、dimensions。
- PromQL 样本映射器应支持从返回 labels 一键设置对象主键、变量值、节点主键和维度映射。
- 用户可配置过滤、聚合、转换规则。
- 用户可配置引用用途，例如用于作业表、节点健康、监控 block、告警分组。
- 保存前显示生成后的高级 JSON/YAML。
- 预览页展示变量生命周期链路：source -> extract/transform -> sample -> usages。
- 复制、导入、导出、禁用、删除影响分析也应围绕同一套生命周期模型，不应绕回内部 JSON 字段。

## 存放位置判断

- 变量语义、查询、提取、维度、转换、健康规则、阈值、单位、格式、tooltip：平台变量生命周期配置。
- 页面结构、block 顺序、表格分页、绑定到哪个集群/角色/节点：监控模板和绑定。
- 部署默认任务：`configs/scheduled-tasks/defaults.json`。
- 通用执行机制、解析器、缓存、权限、API：代码。
