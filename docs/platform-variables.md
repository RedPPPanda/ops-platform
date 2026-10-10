# Platform Variables

平台变量是旧名称。新的产品和配置语义按“平台参数”推进，详见 [platform-parameters.md](./platform-parameters.md)。

平台参数是平台内部统一复用的数据语义层。它不等同于一条 Prometheus 指标，也不等同于某个页面字段；它描述“这个数据在平台里代表什么、从哪里来、如何提取或转换、如何被引用、如何缓存和告警”。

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

平台参数定义由 `CONFIG_ROOT/platform-variables/*.json` 提供，数据库 `platform_variables` 是运行投影。每个 JSON 都是完整定义源；loader 按文件追加加载，不把同 key 文件当成覆盖层：

- 批量默认定义：`configs/platform-variables/variable-patches.json`（文件名虽含 patches，但内容是完整定义数组，不是 key 覆盖层）
- 独立默认定义：例如 `gpfs-pdisk-ok-alert.json`、`slurm-node-abnormal-alert.json`
- 数据库表：`platform_variables`
- 当前主要字段：`key`、`name`、`source_type`、`value_type`、`scope_type`、`unit`、`managed_by`、`category`、`visibility`、`editable`、`config`

所有定义的 `key` 必须全局唯一。重复时投影会失败，并报告重复 key 和两个来源文件。升级 reconciliation 与管理页面写入只修改定义所属文件；不得把合并后的全量定义重新写入 `variable-patches.json`。

`source_type` 只允许 `prometheus` 或 `variable`。对象域写入 `scope_type` / `config.subject_type`，用途写入 `config.usage`。

## 当前变量如何生成

当前流程：

1. `CONFIG_ROOT/platform-variables/*.json` 显式声明平台参数定义；`variable-patches.json` 是其中一个完整定义源。
2. 配置投影同步会把这些定义 upsert 到数据库；启动和运行中的配置读取/采样路径会触发该同步。
3. 页面、监控模板、作业监控、告警和后台任务通过参数 key/id 引用参数。
4. 预览或后台采样根据 `source_type` 和 `config` 执行查询、提取、转换。
5. 采样结果写入 `platform_variable_samples`，后续可供告警、报表、缓存和页面复用。

如果系统里没有接入 Prometheus 数据源，也没有显式导入参数配置包，那么平台只应表现为一个框架，不应自动出现业务参数或示例数据。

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
- 聚合规则变量：说明某类样本如何生成作业字段变量。
- 字段变量：说明某个作业对象字段如何作为变量被展示或引用。
- 派生变量：从作业对象或其他变量计算新值，例如 CPU 利用率、健康状态、健康说明。

现行作业健康仍由配置里的派生变量规则计算。CPU 作业按 `cpu_usage_percent = cpu / allocated_cpu * 100` 判断，低于 `idle_cpu_usage_percent` 标记为疑似闲置，高于 `overloaded_cpu_usage_percent` 标记为疑似超额。GPU 作业不再只用 GPU 利用率判断闲置：`allocated_gpu > 0` 且 GPU 利用率缺失时标记未知；GPU 和 CPU 同时低于各自闲置阈值时才标记疑似闲置；GPU 低于阈值但 CPU 仍在使用时标记为 `gpu_low`（GPU 低利用）。

以 `job.id` 为例，它最终不应只是一个 `job_table` 显示字段。它应该表达：

- 变量语义：作业 ID。
- 对象身份：这个变量属于 `job`，对象主键来自 `job_id`。
- 来源：可以来自 PromQL 样本 label，也可以来自某个作业信息聚合对象。
- 提取：值来自 `labels.job_id` 或聚合对象字段 `job_id`。
- 引用：作业明细表、告警分组、派生变量都可以引用 `job.id`。

当前配置应类似：

```json
{
  "display_enabled": true,
  "display_order": 1,
  "source_kind": "variable",
  "subject_type": "job",
  "usage": "job_table",
  "field": "job_id",
  "formatter": "",
  "generated_by": {
    "type": "job_identity",
    "query_usage": "job_query",
    "labels": ["$job_id_label", "job_id", "jobid"]
  }
}
```

`field` 仍是当前内部聚合对象的读取落点，`generated_by` 才表达变量生成链路。聚合 action 也应声明 `target_variable`，让“Prometheus 样本 -> 作业对象身份 -> 字段变量 -> 展示/告警引用”的链路能被平台统一解析。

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
- 调度任务导入包：`configs/scheduled-tasks/*.json`，仅在显式导入时使用；它描述任务定义、执行策略和缓存/采样范围，不是启动时自动生成的默认任务列表。旧的扁平任务配置不再兼容。
- 通用执行机制、解析器、缓存、权限、API：代码。
