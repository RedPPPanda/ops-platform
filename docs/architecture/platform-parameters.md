# Platform Parameters

> 文档状态：现行产品与配置语义。数据库表名仍可保留 `platform_variables`，但新增设计统一使用“平台参数”概念。

平台参数是平台内部可复用、可调用、可追溯的数据语义单元。它覆盖原来的“平台变量”，但语义更明确：参数不是页面临时变量，也不是 Prometheus 指标本身，而是平台里可以被作业监控、节点健康、看板、告警、报表、调度和权限策略引用的数据定义。

## 为什么改

当前平台变量页把 Prometheus 查询、作业字段、聚合规则、派生值、调度规则和展示字段堆在一个列表里。用户能看到 key，但很难判断：

- 这个参数是什么角色。
- 它从哪些 PromQL 或输入参数生成。
- 它能在哪些模块被调用。
- 它是全局参数，还是只属于 job/node/cluster。
- 哪些配置正在引用它。
- 未来权限和审计应该挂在哪里。

这不符合“平台内参数可任意调用”的目标。任意调用不是所有地方都随便用，而是参数要明确自己的来源、作用域、可用上下文和引用关系。

## 核心模型

平台参数至少表达四层语义：

```json
{
  "parameter_kind": "metric_query | object_identity | object_field | derived | aggregation_rule | display | top | summary | scheduler_rule | discovery_rule | constant",
  "parameter_role": "identity | source | field | rule | summary | top | support | config",
  "source_kind": "prometheus | variable",
  "runtime_type": "promql | transform | job_monitoring | node_health | datasource | scheduler",
  "subject_type": "global | cluster | node | job | user | gpu | filesystem",
  "source": {
    "type": "prometheus | parameter",
    "query": "...",
    "input_selector": {},
    "inputs": []
  },
  "generated_by": {},
  "availability": {
    "scope": "global | subject | cluster | internal",
    "callable": true,
    "contexts": ["job_monitoring", "alert", "dashboard", "report"],
    "visibility": "normal | advanced | internal"
  }
}
```

数据库表名可以暂时继续叫 `platform_variables`，避免为了命名做大迁移；产品和配置语义按“平台参数”推进。平台启动本身不应自动写入业务参数，只有显式导入配置包或用户创建时才会产生参数数据。

如果没有接入 Prometheus 数据源，也没有显式导入任何参数配置包，平台应只保留框架、登录、权限和基础配置能力，不应凭代码自动生成作业、节点、GPU、告警等业务参数。

## 字段含义

- `parameter_kind`：参数本身是什么。它回答“这是查询、对象身份、对象字段、派生值，还是规则”。
- `parameter_role`：参数在平台里扮演什么角色。它回答“这是身份、输入源、字段、规则、汇总还是展示项”。
- `source_kind`：数据最终来自 Prometheus，还是基于已有参数生成。当前只允许 `prometheus` / `variable`。
- `runtime_type`：参数运行时由哪类执行器处理。它必须显式写入配置，不能再由 `source_type` 或后端默认值推断。
- `subject_type`：参数绑定的对象域，例如 `job`、`node`、`cluster`、`global`。
- `availability`：参数可调用范围。它声明是否可被普通模块调用、可用上下文、可见性和作用范围。
- `generated_by`：参数生成链路。它声明该参数由哪些查询、聚合动作、派生表达式或 selector 生成。

## `job.id` 应该怎么表达

`job.id` 不是普通作业表字段，它是作业对象身份参数。它可以被作业表展示，但它的核心角色是 identity。

推荐结构：

```json
{
  "key": "job.id",
  "source_type": "variable",
  "scope_type": "job",
  "config": {
    "parameter_kind": "object_identity",
    "parameter_role": "identity",
    "source_kind": "variable",
    "runtime_type": "job_monitoring",
    "subject_type": "job",
    "field": "job_id",
    "generated_by": {
      "type": "job_identity",
      "input_selector": {
        "parameter_kind": "metric_query",
        "runtime_type": "job_monitoring",
        "source_kind": "prometheus",
        "subject_type": "job",
        "identity_target_variable": "job.id"
      },
      "value_from": "labels",
      "label_candidates": ["$job_id_label", "job_id", "jobid"]
    },
    "availability": {
      "scope": "subject",
      "callable": true,
      "contexts": ["job_monitoring", "alert", "dashboard", "report"],
      "visibility": "normal"
    }
  }
}
```

这里不建议枚举所有 `job.query.*` 输入。枚举会让用户误以为只有列出的变量可生成 `job.id`，并且新增查询参数时容易漏改。更合适的方式是 `input_selector`：所有满足 `parameter_kind=metric_query`、`runtime_type=job_monitoring`、`source_kind=prometheus`、`subject_type=job` 且 `identity.target_variable=job.id` 的查询参数都可以生成 `job.id`。页面负责把 selector 展开成当前匹配到的参数和 PromQL。

## 页面应如何展示

平台参数页面不应只是列表。至少要展示：

- 参数类型：Prometheus 查询、对象身份、对象字段、派生参数、聚合规则、系统规则。
- 对象域：global、cluster、node、job 等。
- 可调用范围：全局、对象域、集群内、系统内部。
- 可用上下文：作业监控、节点健康、看板、告警、报表、调度。
- 来源链路：PromQL、输入参数、selector 展开结果、提取 label、表达式。
- 引用关系：哪些模板、页面、告警、任务或其他参数正在使用它。

## 调度任务怎么定位

调度任务不是“页面里顺手给用户一个默认功能”，而是另一类需要显式导入的配置资产。它的职责是按配置去拉取、预热、采样、聚合或写缓存，用来降低查询延迟、补齐后台结果或生成复用数据。

这类任务应表达：

- 任务类型：比如缓存预热、Prometheus 状态同步、平台参数采样。
- 任务目标：对应哪些数据源、哪些集群、哪些参数、哪些缓存键。
- 任务策略：频率、TTL、批次大小、是否清理过期数据、是否只在部分范围执行。
- 任务创建时必须显式选择 Prometheus 数据源，不能靠空配置自动生成“默认任务”。
- 任务来源：来自显式导入的配置包，而不是服务启动时自动生成。
- 任务状态：启用、停用、上次执行结果、最后成功时间、最近错误。

因此：

- 页面可以保留“调度任务”入口，但入口展示的是导入后的配置和运行状态。
- `configs/scheduled-tasks/*.json` 这类文件应被视为配置包，不是默认启动数据。
- 旧的扁平任务配置和默认生成任务已经删除，不再保留兼容入口；现有旧记录必须删除后按新 schema 重建。
- 没有导入配置包时，平台不应默认生成缓存预热或采样任务。
- 后续新增任务类型时，优先新增配置项和导入包，而不是在代码里补一套默认任务。

推荐的任务定义结构是分层的，不再把所有内容塞到一个扁平 JSON：

```json
{
  "source": {
    "kind": "prometheus",
    "data_source_ids": [1],
    "cluster_ids": [101, 102]
  },
  "query": {
    "mode": "status_sync",
    "template": "up{cluster=\"$cluster\"}"
  },
  "transform": {
    "mode": "none"
  },
  "sink": {
    "kind": "cache",
    "target": "cluster_summary",
    "ttl_seconds": 120
  },
  "policy": {
    "sync_cluster_status": true
  }
}
```

这几层分别回答：

- `source`：从哪个数据源、哪些集群取。
- `query`：查什么、怎么查。
- `transform`：查完如何处理。
- `sink`：结果写到哪里。
- `policy`：是否执行、执行多少、执行频率相关的约束。

## 近期改造顺序

1. 在配置和保存逻辑中补齐 `parameter_kind`、`parameter_role`、`availability`。
2. 在配置和保存逻辑中补齐 `runtime_type`，后端不再按旧 `usage` 推断执行器。
3. 将页面文案从“平台变量”改为“平台参数”，列表增加“参数类型”和“可调用范围”。
4. 将 `job.id` 这类身份参数升级为 `parameter_kind=object_identity`，并用 `generated_by.input_selector` 表达来源规则。
5. 在预览/详情中展开 selector，显示实际匹配到的 `job.query.*` 和 PromQL。
6. 后续再把权限、审计、告警引用挂到 `availability` 和引用关系上。
7. 调度任务也应改成配置导入模型，页面只负责配置、启停和运行状态，不再承担默认任务生成逻辑。
