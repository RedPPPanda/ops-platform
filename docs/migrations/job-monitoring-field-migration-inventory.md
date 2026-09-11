# 作业监控字段迁移清单

> 文档状态：迁移清单。用于核对字段来源、消费者和兼容边界，不作为独立架构规范。

状态：开发机的新定义采集与持久化运行时已启用；作业当前页和归档前处理已接入稳定字段投影。六条时间查询及 CPU/内存/GPU 申请量查询已从旧运行计划正式下线，`job.internal_id`、节点集合、五个调度标量字段、用户/角色/程序集合、GPU 设备身份、命令/目录详情，以及 CPU、内存、IO、普通进程和 GPU 实时数值均已切换到新定义。告警影响审计确认现有作业规则已通过稳定投影消费，无需切换执行器或通知路径。

## 第一批字段

| 稳定字段 | 当前旧配置来源 | 当前硬编码方式 | 新定义中的目标映射 | 迁移状态 |
| --- | --- | --- | --- | --- |
| `job.id` | 作业监控执行计划及 identity rules | `job_id` 被写入身份规则与查询标签候选 | `job.id ← job_id` | 多条正式定义共同使用并验证 |
| `job.internal_id` | 节点分配与详情聚合动作 | 多组标签候选写入内部 JobId，数组展示分组依赖该字段回找内部身份 | `job.internal_identity` 当前节点精确关联后 `job.internal_id ← job_id` | 73/73 一致，已正式发布并移除 2 个旧 action |
| `job.array_job_id` | 多个作业查询的 aggregation actions | `array_job_id`、`arrayjobid`、`ArrayJobId` 候选散落在动作中 | `job.array_job_id ← array_job_id` | 32/32 一致，已正式发布 |
| `job.array_task_id` | 多个作业查询的 aggregation actions | `array_task_id`、`arraytaskid`、`ArrayTaskId` 候选散落在动作中 | `job.array_task_id ← array_task_id` | 32/32 一致，已正式发布 |
| `job.user` | 全量调度器作业信息 | 标签候选与赋值动作散落在旧模板中 | `job.scheduler_info` 标签映射 | 375/375 一致，已正式发布 |
| `job.users` | 调度骨架用户集合 | `cluster_info` / `cluster_state` 分别收集并去重 | `job.scheduler_info` 字符串集合映射 | v14 已发布，385/385 一致，2 个旧 action 已退役 |
| `job.roles` | 调度、GPU、程序查询的节点角色并集 | 四条查询分别收集并去重 | `job.runtime_collections` 字符串集合映射 | v6 已发布，最终 365/365 一致，4 个旧 action 已退役 |
| `job.programs` | 调度、GPU、程序查询的程序并集 | 四条查询分别收集并去重 | `job.runtime_collections` 字符串集合映射 | v6 已发布，最终 365/365 一致，4 个旧 action 已退役 |
| `job.gpu_process_names` | GPU 分配查询的进程标签 | 四条查询均配置收集，但仅 GPU 查询实际有 `process` 标签 | `job.gpu_process_collection` 字符串集合映射 | v2 已发布，最终 41/41 一致，4 个旧 action 已退役 |
| `job.gpu_indexes` / `job.gpu_uuids` | GPU 分配指标中的 UUID 与 GPU 信息指标中的序号 | 旧 `collect_device_identity` 同时填充类型字段并投影为单一兼容字段 | `job.gpu_device_identity` 关联 UUID 与序号后分别执行字符串集合映射 | v4 已发布，最终两个字段均 39/39 一致，4 个旧 action 已退役 |
| `job.gpu_identity` | 作业监控默认 GPU 身份展示字段 | 序号与 UUID 共用同一兼容命名空间 | 消费层优先以 `job.gpu_indexes` 生成兼容值，无序号时才回退 UUID | 开发机 44/44 GPU 作业无混合值，菜单、列和展示切换不变 |
| `job.sources` | 六条活动查询的静态参与标记及程序指标的 `source` 标签 | 聚合过程写入并由归档保留，用于残留程序过滤和详情记录分类 | 不迁入指标定义；继续作为执行层 provenance | 3 个无标签空 action 已退役，1 个标签收集和 6 个执行标记保留 |
| `job.command` / `job.workdir` | 节点本地作业详情的多级候选标签 | `second_cmdline → first_cmdline → script_path`；`working_dir → submit_dir` | `job.execution_details` 在 PromQL 中按相同优先级归一化 | v3 已发布，最终两个字段均 219/219 一致，2 个旧 action 已退役 |
| `job.account` / `job.stdout` / `job.stderr` | 详情 action 声明的标签 | 当前 exporter 原始指标不提供这三个标签 | 不伪造定义输出，元数据标记 `source_unavailable` | 497 条原始样本覆盖均为 0，3 个永久空 action 已退役 |
| `job.gpu_processes` | 节点 GPU 作业进程数按作业求和 | `set_field` 写入实时类型字段 | `job.runtime_gpu_processes ← value` | v3 已发布，最终 42/42 一致，旧 writer 已退役 |
| CPU/内存/IO/普通进程/GPU 显存实时值 | 多个节点指标按作业求和，部分带 rate 或主备来源 | 实时类型字段覆盖及零值回退 | 6 个独立定义按旧聚合语义映射稳定数值字段 | v3 均已发布并绑定；同时间点连续两轮全部精确一致，8 个旧 writer 已退役 |
| `job.name` | 全量调度器作业信息 | 旧规则忽略 literal `job_name` 占位符 | 映射配置 `ignored_values: ["job_name"]` | 362/362 一致，3 个占位符已过滤 |
| `job.partition` / `job.state` | 全量调度器作业信息 | 标签候选与状态归一化散落在旧模板中 | `job.scheduler_info` 标签映射 | 375/375 一致，已正式发布 |
| `job.reason` | 全量调度器作业信息及节点原因清洗 | 运行态节点列表会从原因字段移除 | `job.scheduler_info` 条件映射 | 363/363 一致，已正式发布；358 个节点型原因由条件过滤 |
| `cluster.code` | 数据源/集群绑定及指标标签 | 当前由查询上下文隐含决定 | `cluster.code ← cluster` | 已按集群精确匹配 |
| `job.allocated_cpu_cores` | 作业资源聚合 | 旧聚合动作写入类型字段 | `job.allocated_cpu_cores ← value` | 391/391 一致，已正式发布 |
| `job.allocation_source` / `job.allocation_accuracy` | CPU 申请量聚合 | 两个静态 action 写入来源和精度 | CPU 定义的常量缺失策略 | 367/367 一致，已随 CPU v25 发布 |
| `job.allocated_memory_bytes` | 作业内存申请量聚合 | 旧聚合动作写入类型字段 | `job.allocated_memory_bytes ← value` | 367/367 一致，已正式发布 |
| `job.memory_limit_set` | 作业内存申请量聚合 | `set_bool_from_number > 0` | 数值按大于 0 转换为布尔值 | 367/367 一致，已随内存 v20 发布 |
| `job.allocated_gpu_count` | 作业 GPU 申请量聚合 | 旧聚合动作写入类型字段 | `job.allocated_gpu_count ← value` | 最新 61/61 一致，GPU v17 已发布 |
| `job.node` / `job.nodes` | 节点分配信息聚合 | 多个样本写入旧列表变量 | `job.node ← node`，消费时聚合为 `job.nodes` | v24 已发布并绑定；查询窗口 120 秒，失效窗口 900 秒 |
| `job.submit_time` | 提交时间查询 | 旧 `set_time_field` 动作写入 | Unix 秒数值 | 387/387 一致，已正式发布 |
| `job.start_time` | 开始时间查询 | 旧 `set_time_field` 动作写入 | Unix 秒数值 | 377/377 一致，已正式发布 |
| `job.elapsed_seconds` | 运行时长查询 | 旧聚合动作写入 | 秒数值 | 387/387 一致，已正式发布 |
| `job.queue_seconds` | 排队时长查询 | 旧聚合动作写入 | 秒数值 | 387/387 一致，已正式发布 |
| `job.time_limit_seconds` | 时间限制查询 | 旧聚合动作未进入当前归档 | 秒数值 | 379 条来源自洽，作为缺失补充发布 |
| `job.time_left_seconds` | 剩余时间查询 | 旧聚合动作未进入当前归档 | 秒数值 | 379 条来源自洽，作为缺失补充发布 |

## 当前旧配置的关键位置

- `configs/metric-templates/job-monitoring-default.json`
  - 作业 ID 的执行计划身份变量：约第 2474 行。
  - `job.id` identity rule：约第 2627 行。
  - `job.id` 页面字段：约第 2861 行。
  - 数组父/子 ID 的 aggregation actions：约第 1557、1641、1675、1709、1743、2143 行。

这些位置中的稳定字段 writer 已在后续批次收口。仍保留的查询和规则负责作业发现、同轮活性、来源事实、观测时间或回滚兼容；原始标签只有在承担这些执行层语义时才继续存在，不能再把它们笼统列为“字段尚未迁移”。

## 新运行计划的迁移顺序

1. 使用已发布的指标定义读取完整 PromQL 与字段映射。
2. 使用定义中明确勾选的全部唯一键构造身份；作业资源通常为 `cluster.code + job.id`，节点归属还必须包含 `job.node`，不得由后端固定字段集合。
3. 将 `job.array_job_id`、`job.array_task_id` 写入新的稳定字段结果。
4. 与现有作业监控输出逐字段比较；开发机采集任务写入独立的新结果表，业务投影把稳定结果同步到现有类型字段，并在投影后重算派生字段。
5. 已移除稳定字段的旧 aggregation writers；继续保留作业发现、活性、来源事实和回滚所需的执行层规则。正式前端不展示“兼容计划”。

当前开发机已为数组信息、调度信息、节点归属、CPU、内存、GPU、六个时间/时限、集合、详情和实时数值定义配置 `job_monitoring.current` 使用位置。节点归属的多行结果先去重排序并聚合为 `job.nodes`；稳定结果已进入实时与归档投影，对应旧 writer 已完成退役，派生健康字段在投影后按原计算层重算。

## 旧 aggregation actions 下线盘点（2026-08-26）

旧模板原有 51 个 action 会写入本轮已经定义的稳定字段。按字段计数为：`job.nodes` 7 个，`job.array_job_id` / `job.array_task_id` 各 6 个，`job.name` / `job.partition` 各 6 个，`job.state` 5 个，`job.user` 4 个，`job.reason` 2 个，其余 CPU、内存、GPU、提交/开始/运行/排队/时限字段各 1 个。九条旧查询的运行规则、活跃二级来源的重复 action、7 个节点 action 及调度骨架的 10 个标量 action 现已全部收口；上述 51 个旧稳定字段 writer 已退役，并额外移除 2 个 `job.internal_id` action。

| 旧查询组 | 已被定义覆盖的动作 | 同组仍承担的职责 | 当前结论 |
| --- | --- | --- | --- |
| `cluster_info` / `cluster_state` | 用户、名称、分区、状态、原因、节点，共 12 个 | 建立作业分组和有效状态，保留来源、观测时间和 `touch` | 稳定字段 action 已收口；查询作为实时管线和归档骨架保留 |
| `node_allocation_info` | 节点、用户、分区、名称、数组父/子 ID，共 6 个 | 作业发现、来源、观测时间和 `touch` | 内部身份与节点关系已由定义接管；剩余执行层职责保留 |
| `gpu_info` / `program_info` / `detail_info` | 节点、名称、分区、状态、用户及数组 ID，共 16 个 | GPU/程序运行事实、来源、观测时间和 `touch` | 稳定字段 action 已逐项收口；只保留不能由周期定义伪造的执行层职责 |
| `allocated_cpu` / `allocated_memory` / `allocated_gpu` | 三个申请资源字段，共 3 个 | CPU 还设置申请来源和精度；内存还设置 limit 标记；这些值参与派生健康说明 | 三条申请量定义均已接管，旧查询全部停用；运行时 CPU/GPU 查询仍保留 |
| 提交、开始、运行、排队四组 | 四个时间字段及重复数组 ID，共 12 个 | 原 `touch` 可见性已由调度骨架覆盖 | 旧查询已从运行计划正式下线，兼容配置禁用保留 |
| 总时限 / 剩余时限 | 两个时限字段，共 2 个 | 原 `touch` 可见性已由调度骨架覆盖 | 旧查询已从运行计划正式下线，兼容配置禁用保留 |

盘点同时确认旧执行计划把上述大部分查询标记为 `required=true`；只删 action 而不调整执行计划仍会继续发起重复 PromQL。最终下线需要同时处理查询必需性、作业分组可见性、归档写入和派生字段依赖，不能只按字段比对结果机械删配置。

### 第一批停用结果（开发机，2026-08-26）

- `job.query.submit_time`、`start_time`、`elapsed_seconds`、`queue_seconds`、`time_limit_seconds`、`time_left_seconds` 已在执行计划中设为 `required=false、enabled=false`，因此旧实时/归档管线不再请求这六条 PromQL。原 identity 和 aggregation 规则仍保留，恢复两个布尔值即可原样回滚。
- 配置校验已明确区分“未配置”和“已配置但禁用”：identity/aggregation 规则可以继续引用禁用查询，但仍会拒绝引用执行计划中完全不存在的键。
- 首轮发现数组作业同时存在展示 ID 和内部 ID 时，投影只合并第一个命中的身份，导致时间字段未补齐。现已改为合并全部候选身份的互补字段，并禁止把 JSON `null` 写入归档稳定字段。
- 修复后连续两轮归档均成功。最近一轮活动作业为瀚海 22 共 212 个、瀚海 25 共 166 个；提交/运行/排队字段为 375/378，开始时间为 369/378，总时限和剩余时限为 368/378。未出现新的原因变化、状态异常或作业整体消失，健康计算仍由原计算层完成。

### 第二批停用结果（开发机，2026-08-26）

- CPU 定义新增 `job.allocation_source`、`job.allocation_accuracy`，内存定义新增 `job.memory_limit_set`。真实校验和逐字段比对均为 367/367 一致，拒绝、转换失败、平台缺失和字段差异均为 0；CPU 发布 v25，内存发布 v20，并分别物化 367 条。
- 布尔转换统一为旧 `set_bool_from_number` 的语义：有限数值大于 0 为 `true`，0 和负数为 `false`。真实来源中 95 个内存申请值大于 0、其余为 0 或缺失，避免用常量默认值错误标记无上限作业。
- 定义投影后会重新计算 CPU 利用率、`job.health`、健康说明和申请量说明；`job.health` 仍属于计算层。实时和归档读取使用相同顺序，旧 CPU/内存查询不再是派生字段的隐含前置条件。
- 多定义合并时 JSON `null` 不再覆盖已有计算值。开发机 A/B 使用全新缓存键验证：瀚海 22 的共同作业健康分布与旧查询开启时一致；瀚海 25 的低利用、正常和超额分布分别为 19、140、3，抽样作业的 CPU、申请 CPU、CPU 百分比、健康状态和说明一致。
- `job.query.allocated_cpu`、`job.query.allocated_memory` 已设为 `required=false、enabled=false`。旧 identity/aggregation 规则暂时保留为布尔开关回滚点；调度骨架、运行时 CPU/GPU、节点和详情查询没有停用。
- 停用验证期间发现后端重启会并发启动定义采集与归档；归档抢先读取过期定义时曾在开发机写入 308 条错误健康变化，随后恢复又产生对应反向事件，未做破坏性删除，也未发送外部通知。归档任务现显式在执行前刷新发布定义，并与独立采集任务互斥；刷新失败则整次归档失败。候选字段读取也会跳过旧 JSON 空别名，继续使用稳定字段或类型字段。
- 修复后首次恢复归档处理 382 个作业，活动健康分布恢复为正常 302、低利用 37、超额 11、GPU 低利用 4、等待 9、未知 25；连续第二次归档没有字段丢失，只有实时利用率阈值变化产生的少量健康波动。

### 第三批停用结果（开发机，2026-08-26）

- `job.query.allocated_gpu` 的旧规则只有写入 `job.allocated_gpu_count` 和 `touch`，没有 CPU 来源/精度或内存 limit 一类附属语义；作业分组可见性继续由调度器骨架建立。
- GPU v17 重新执行真实校验得到 61 条有效样本，逐作业比对 61/61 一致；拒绝、转换失败、平台缺失、字段差异和身份冲突均为 0。
- 开启和关闭旧 GPU 查询分别执行真实归档后，共同的 388 个作业中 `job.allocated_gpu_count` 为 388/388 一致，62 个非空值的覆盖数量也完全一致。连续归档只出现由实时 CPU/GPU 利用率跨阈值导致的健康变化，没有原因变化或状态变化。
- `job.query.allocated_gpu` 已设为 `required=false、enabled=false`；当前共九条旧查询停用。旧 identity/aggregation 规则仍暂留为开发阶段回滚点，GPU 使用率、显存、进程、设备身份等运行时查询没有停用。

### 活跃查询第一批 action 收口（开发机，2026-08-26）

- 从 `node_allocation_info` 移除重复写入用户、分区和作业名的 3 个 action；节点集合、数组父子 ID、内部作业 ID、来源和 `touch` 保留。
- 从 `gpu_info`、`program_info` 各移除分区、作业名和状态 3 个 action；节点、角色、程序、GPU 身份、进程名、来源和观测时间保留。
- 从 `detail_info` 移除用户、分区、作业名和状态 4 个 action；账户、数组身份、内部作业 ID、命令、工作目录、标准输出/错误、来源和观测时间保留。
- 共移除 13 个只负责重复展示字段的 action。停用前后真实归档的 351 个共同作业中，`job.user`、`job.name`、`job.partition`、`job.state` 均为 351/351 一致，页面标签也全部一致；归档没有产生状态变化或原因变化事件。
- 这些二级查询仍正常执行并承担集合、身份和详情职责；调度器 `cluster_info` / `cluster_state` 继续建立作业分组及有效状态，新定义投影继续作为稳定字段来源和缺失补充。

### 数组别名与第二批 action 收口（开发机，2026-08-26）

- 已发布定义投影前移到原始查询聚合结束、数组别名合并之前；内部 JobId 的聚合组现在可以先读取稳定数组父/子 ID，再按 `父ID_任务ID` 合并或改名。定义结果仍会在规范化后再次补充普通字段，两个阶段共用同一套发布绑定和失效过滤。
- 第一次停用实验发现原 `job.array_info` 只查询集群级节点指标，本轮只覆盖瀚海 25，瀚海 22 的 24 个节点本地数组任务未进入定义，因此立即恢复旧 action。定义查询随后改为集群级 `cluster_ext_slurm_job_node_info` 与节点本地 `node_ext_slurm_job_local_info` 的联合来源；真实校验覆盖瀚海 22 共 24 条、瀚海 25 共 30 条，恢复归档后 54/54 一致。
- 联合定义已发布为 v22 并物化 55 条。最终只读比对中 55 条来源有 54 条进入当前作业表，父/子数组字段 54/54 一致，另 1 条为尚未进入平台当前表的新来源作业；没有集群歧义或来源身份冲突。
- 数组别名合并补齐“展示组不存在时直接把内部组迁移为展示 ID”的路径；归档读取合并内部候选字段时不再让内部定义的 `job.id` 覆盖当前展示 ID。两个集群所有 API 记录的 `id` 与稳定 `job.id` 一致，活动表中内部 ID 与展示 ID 的重复数为 0。
- `node_allocation_info` 和 `detail_info` 中各 2 个数组父/子 ID action 已移除，共再收口 4 个活跃 action；节点集合、内部 JobId、账户和详情字段保留。最终归档没有状态变化或原因变化事件。

### 自然调度身份冲突修复（开发机，2026-08-27）

- 自然调度观察发现节点侧 `node_ext_slurm_job_local_info` 会保留同一节点上已结束数组任务的旧标签组合。例如内部 ID `1133404` 当前对应 `1133403_2`，但同一时刻仍残留 `_15`、`_16`、`_17` 等旧时序；原身份解析查询直接合并节点来源后，使 `_17` 同时映射到 `1133419` 和 `1133404`，从而让 9 个依赖定义整批拒绝物化，归档按护栏停止。
- `job.identity_resolution` 的来源查询已改为：先从集群调度指标 `cluster_ext_slurm_job_info.reason` 取得当前分配节点，与节点指标的 `instance` 归一化节点名后精确关联，只接受当前分配节点上的内部 ID；没有可关联节点的任务继续使用集群侧数组展示 ID 作为安全兜底。
- 新查询真实校验为 75 条样本、75 个唯一映射，拒绝、重复和转换失败均为 0，并已发布为 v14。重点样本恢复为 `_17 → 1133419`、`_20 → 1133422`、`_2 → 1133404`。
- 身份定义以及 CPU、内存、GPU、提交/开始/运行/排队/总时限/剩余时限 9 个依赖定义均已重新执行运行时预览和物化；未解析、身份冲突和拒绝均为 0，结果规模分别为 CPU/内存及多数时间字段 356 条、开始时间 347 条、时限 349 条、GPU 57 条。
- 08:51 的下一轮统一自然采集已再次成功物化全部 14 个已发布定义，未再出现 `identity alias` 错误。该修复仅更新开发机数据库中的已发布定义版本，没有连接或修改部署机。
- 随后两轮开发机归档均成功。首轮在归档中断后处理 355 个作业，集中补记 28 个新作业、46 个节点型原因清空以及 29 个 `unknown → normal` 健康恢复；第二轮处理 353 个作业，只写入 3 条新增样本和 4 条节点样本，事件收敛为 3 个新作业、1 个状态变化、2 个原因变化及 22 个实时利用率阈值变化，没有字段丢失、身份冲突或归档失败。

### 内部作业 ID 来源切换（开发机，2026-08-27）

- 新增并发布 `job.internal_identity` 定义，从当前分配节点精确关联后的 `node_ext_slurm_job_local_info.job_id` 输出 `job.internal_id`，同时保留数组父/子字段用于建立展示 ID 别名；发布校验为 73 条样本、73 个唯一身份，拒绝、重复和转换失败均为 0。
- 双读接口新增 `job.internal_id` 比较支持。旧 action 开启时，内部 ID、数组父 ID 和数组任务 ID 均为 73/73 一致，无平台缺失、身份歧义和来源冲突。
- 首次移除旧 action 的实验发现定义结果只按内部 ID 建索引，展示 ID 分组无法在没有旧内部 ID 候选时找到投影；当即恢复旧 action。投影层随后改为同时按内部 ID 和 `数组父ID_数组任务ID` 建索引，并增加回归测试。
- 修复后再次移除 `node_allocation_info`、`detail_info` 中写入 `job.internal_id` 的 2 个 action，强制同步开发机指标模板并执行真实归档。归档处理 353 个作业，未产生字段样本回退；双读继续保持三个身份字段 73/73 一致，活跃模板中的旧内部 ID 写入已为 0。
- `job.internal_id.config.generated_by` 已从过时的聚合 action 描述改为指向 `job.internal_identity` 与 `job_monitoring.current`，避免血缘说明继续声称已删除的执行关系。

### 九条旧查询正式下线（开发机，2026-08-27）

- 从作业监控模板中正式删除 CPU/内存/GPU 申请量以及提交、开始、运行、排队、总时限、剩余时限九条旧查询的全部运行引用：9 个 `execution_plan.queries` 条目、9 个 `identity_rules.inputs` 和 9 个 `aggregation_rules`。模板中上述变量键的运行引用计数已为 0，节点集合、调度骨架、实时利用率及详情查询未改动。
- 旧平台变量没有删除。9 个 `job.query.*` 和对应的 9 个 `job.aggregation.*` 兼容对象均设为 `enabled=false`，保留原键、PromQL、配置内容和审计能力；开发机数据库核验为 18 个禁用、0 个启用。
- 强制同步指标模板和平台变量投影后，配置诊断为 `ok`，所有模块错误和警告均为 0。正式下线后的首轮归档成功处理 355 个作业，身份双读为 72/72 一致；禁用聚合兼容对象后的复验归档成功处理 354 个作业，15 个已发布定义全部刷新成功，没有写入新的字段样本。
- 最后一轮只产生 11 个实时健康变化事件，均为 CPU/GPU 利用率跨阈值（`normal`、`idle`、`gpu_low`、`overloaded`）变化，没有状态、原因或身份事件。

### 节点集合第一批 action 收口（开发机，2026-08-27）

- 双读接口新增节点集合语义：定义中的多行 `job.node` 会先去重、排序并聚合为 `job.nodes`，节点不同不再被误报为重复身份冲突；旧平台的 `nodes` / `job.nodes` 同样按集合规范化后比较。
- `job.node_membership` 查询已从单一 `cluster_ext_slurm_job_node_info` 扩展为调度器节点关系与 `node_ext_slurm_job_local_info` 的联合来源。普通作业按当前调度器 `cluster + job_id` 过滤节点侧残留，数组作业继续按数组父/子 ID 与当前分配节点精确关联；同时新增数组父/子字段映射，使定义投影可直接命中展示 ID。
- 扩展定义真实校验通过并发布为 v17。归档前的完整 A/B 为 311/311 一致，节点集合、数组父 ID、数组任务 ID 均无差异、无平台缺失、无集群歧义和无来源冲突；配置切换后的复验随实时作业变化为 307/307 一致。
- 已从 `cluster_info`、`cluster_state` 和 `node_allocation_info` 各移除 1 个 `job.nodes` 写入 action，共收口 3 个；前两条查询本身不返回节点标签，第三条的节点关系已由发布定义接管。三个查询仍保留并继续承担调度骨架、状态、来源和 `touch` 等职责。
- GPU 与程序查询中的 4 个节点 action 暂时保留。它们包含节点指标短暂消失时的历史/实例名兜底语义，必须先纳入定义并验证反向覆盖与失效窗口，不能仅凭当前来源侧 0 mismatch 直接删除。
- 强制同步开发机指标模板后，数据库活跃模板确认只剩 4 个 `job.nodes` action；配置诊断错误和警告均为 0。切换后的归档成功处理 346 个作业、刷新全部 15 个发布定义，并写入 362 条节点样本。

### 节点集合第二批 action 收口（开发机，2026-08-27）

- 双读补充反向覆盖：数组来源统一按 `数组父ID_数组任务ID` 分组，避免内部 ID 与展示 ID 重复计数；同时分别报告即时查询缺口 `missing_in_raw_definition` 和仍在有效期内的物化定义缺口 `missing_in_definition`。定时双读只把后者作为切换失败条件，指标短暂抖动但物化关系仍有效时不再误报。
- `job.node_membership` 已把 GPU 分配与程序指标纳入即时联合查询。两类节点侧历史标签都先与当前 `cluster_ext_slurm_job_info` 按作业身份关联，再从调度器补齐数组父/子 ID；GPU 和程序 exporter 中未被当前调度器确认的旧作业不会进入定义。
- 曾验证 15 分钟 PromQL 历史窗口，虽能把反向缺口降为 0，却同时带回 21 个已离开平台当前表的旧作业，其中包括一批已结束数组任务，因此该草稿未发布并已恢复为即时查询。节点关系改由物化层延长保留：`stale_after_seconds` 从 180 调整为 900，覆盖三轮 5 分钟归档，同时不会单独创建已结束作业。
- 安全查询已校验并发布为 v22，最近一次物化得到 455 条节点关系，统一失效窗口为 15 分钟。即时来源持续变化时，正向集合比较仍保持 325/325 一致，无字段差异、身份冲突或集群歧义。
- 活跃作业中共有 50 个带节点的 GPU 作业，全部同时具备调度器节点、本地作业或程序来源，GPU 独占节点候选为 0。基于该结果，已移除 `gpu_info` 的 `collect_from_label` 与 `collect_instance_hostname` 两个节点 action；切换后归档成功处理 355 个作业，节点集合正向比较仍为 325/325 一致。
- 程序查询中的 2 个节点 action 继续保留。当前仍有少量运行作业只在旧作业表中保留已知节点、即时来源和新物化表均暂缺；需要等待 v22 的 900 秒保留窗口覆盖一次指标恢复周期后再判断最终退役。

### 节点定义错峰采样修复（开发机，2026-08-27）

- v22 完整运行超过 900 秒后执行正式门禁：来源侧 327 个作业节点全部一致，但物化反向缺口仍有 3 个，因此没有删除 `program_info` 最后 2 个 action。
- 缺口作业的调度器、节点本地和程序指标会在不同抓取时刻出现。v22 使用即时向量关联，只有两侧在同一查询时刻都存在时才能首次物化；900 秒失效期只能保留已经物化的关系，无法修复从未被同时采到的关系。
- 已验证并发布 v24：所有调度器、节点关系、本地作业、GPU 和程序输入先使用 `last_over_time(...[2m])` 对齐，再执行当前身份关联；120 秒与平台 `missing_history_grace_seconds=120` 一致。相比曾否决的 15 分钟实验，2 分钟版本没有带回已结束作业，验证时唯一平台缺失是尚未完成归档的新作业。
- v24 校验通过并物化 449 条关系，随后归档成功处理 358 个作业；切换后正向节点集合 325/325 一致，无字段差异、身份冲突、集群歧义或平台缺失。发布后首轮仍有 6 条旧平台保留关系尚未进入新物化表，因此最后 2 个程序 action 继续保留。

### 节点集合旧 action 全部退役（开发机，2026-08-27）

- v24 连续运行约 20 分钟后再次执行门禁。第一次手动归档恰好与 10:29 自然调度重叠，接口返回 `task is already running`；自然归档随后正常完成，处理 358 个作业，任务状态为 `success`，并非归档故障。
- 自然归档后的正向节点集合为 327/327 一致，无字段差异、身份冲突、集群歧义或平台缺失。物化反向缺口仍随实时作业变化为 4 至 6 个，逐条核验均来自旧作业表长期保留的 `cluster_ext_slurm_job_node_info` / `node_ext_slurm_job_local_info` 节点值，不是程序指标独占来源。
- 活跃作业中 `program_info` 有来源但缺少调度器节点、本地作业两类主要节点来源的候选为 0。保留程序节点 action 不能关闭上述反向缺口；缺口应继续作为“旧表粘性值与定义有效期不同”的诊断项，而不再误认为程序 action 的实际依赖。
- 已移除 `program_info` 的 `collect_from_label` 和 `collect_instance_hostname` 两个节点 action。至此旧模板中写入 `job.nodes` 的 7 个 action 全部退役；GPU/程序查询本身仍保留，继续采集角色、程序、进程、设备身份、来源和观测时间。
- 强制同步模板后配置诊断错误和警告均为 0。切换后归档成功处理 358 个作业，活动带节点作业仍为 333，写入 0 条新节点样本；双读正向继续为 327/327 一致。反向 6 条粘性关系没有因删除程序 action 增加，也没有导致节点集合回退。

### 节点反向缺口分类收口（开发机，2026-08-28）

- 节点双读会从当前活动作业模板动态统计仍能写入 `job.nodes` / `nodes` 的旧聚合 action，不依赖手工声明。模板状态无法确认时采用保守策略，不会把缺口降级为粘性值。
- 平台当前表有节点，但即时定义与有效物化结果都没有覆盖，且活动旧节点 writer 已为 0 时，反向缺口分类为 `legacy_sticky_node_value`。该计数保留在诊断和历史运行汇总中，但不再进入 `missing_in_definition` 发布/定时门禁；即时来源存在但没有物化、旧 writer 仍活动或 writer 状态未知时仍是可行动失败。
- 接口同时返回 `node_reverse_gaps_total`、`legacy_sticky_node_values`、`active_legacy_node_writers` 和模板检查错误，诊断样本包含旧表的最后观测与最后看见时间；定时任务消息也会显式报告这些计数。
- 开发机真实复验确认活动旧节点 writer 为 0。显式刷新节点定义并归档 2 个集群、379 个作业后，节点集合 310/310 一致、字段差异 0、可行动反向缺口 0、当前粘性值 0；定义侧另有 1 个尚未进入平台当前表的新作业，属于采集与归档时间窗口。

### 调度标量字段 action 全部退役（开发机，2026-08-27）

- `job.scheduler_info` 负责 `job.user`、`job.name`、`job.partition`、`job.state`、`job.reason` 五个稳定字段。切换前真实双读为 356/356 一致，五个字段均为 0 差异；随后先从 `cluster_info` 移除 5 个旧 action，并保留 `cluster_state` 的同组 action 作为阶段性兜底。
- 实时复验暴露同一作业在调度状态切换期间会短暂保留多条标签 series，原因可同时出现 `(None)`、QOS、Priority 或 Resources。定义查询最终改为 `topk by (cluster, job_id) (1, timestamp(cluster_ext_slurm_job_info))`，按作业选择时间戳最新的一条；v12 校验得到 384 条样本、384 个唯一身份，重复、冲突、拒绝和转换失败均为 0。
- 归档前物化与主查询之间存在约十秒实时窗口：一次复验中恰有 22 个数组子任务在物化之后出现，因此旧表名称暂为空；下一轮显式物化和归档后全部追平。这属于实时作业新增窗口，不是字段映射丢失，切换门禁仍要求同一轮归档后的共同作业逐字段一致。
- 在 `cluster_info` 第一批 5 个 action 移除后，追平归档的双读为 379/379 一致。随后从 `cluster_state` 移除最后 5 个 action，两个骨架查询写入上述五个字段的 action 均降为 0。
- 强制同步模板后配置诊断为 `ok`，错误和警告均为 0。最终显式物化 404 条并归档 404 个作业，双读 404/404 一致；五个字段均无差异，来源重复、身份冲突、平台缺失和定义缺失均为 0。
- `cluster_info` / `cluster_state` 查询没有删除；该阶段结束时每条保留 9 个动作，用于收集角色、用户集合、程序、GPU 身份、进程名和来源，以及维持 `touch` 与观测时间；本轮不改变前端菜单或展示格式。

### 用户集合 action 全部退役（开发机，2026-08-27）

- 定义字段类型新增 `string_list`，重复身份的集合字段可使用 `union` 策略做稳定去重排序；现有平台变量中以 `value_type=table`、`formatter=list` 表达的对象字段会作为字符串集合进入定义目录。定义物化、当前结果投影和双读均使用同一集合语义。
- 定义投影不再只写稳定 `values`：`job.users`、`job.roles`、`job.programs` 等集合会同步合入实时聚合的类型集合，避免最终 `finalize_rules` 用空的旧集合覆盖定义结果；归档/API 项目投影也会合并类型字段与稳定字段。
- `job.scheduler_info` 新增 `job.users ← user` 映射，类型为 `string_list`、冲突策略为 `union`，并发布为 v14。发布前真实校验为 381 条样本、381 个唯一身份，双读共同作业的 `job.users` 为 380/380 一致，0 重复、0 冲突；另 1 个来源作业尚未进入平台当前表。
- 先从 `cluster_info` 删除用户集合 action。首轮归档期间有新作业出现在上一次定义物化之后，产生 1 个临时集合缺口；显式物化并追平归档后，整体字段与 `job.users` 均为 385/385 一致。
- 随后从 `cluster_state` 删除最后一个用户集合 action。最终两个骨架查询写入 `job.users` 的 action 均为 0；显式物化及归档处理 385 个作业，双读 385/385 一致，集合字段无差异，来源重复、身份冲突、平台缺失和定义缺失均为 0。
- `job.users.config.generated_by` 已改为指向 `job.scheduler_info → job.users → job_monitoring.current`。本轮只减少每条调度骨架的 1 个集合 action，两条查询仍各保留角色、程序、GPU 身份、进程、来源、观测时间及 `touch` 等 8 个动作。
- 指标定义编辑器补充“文本集合”和“集合并集”选项，使 v14 可继续在页面中无损编辑；作业监控菜单、列配置和展示格式没有变化。

### 角色与程序集合 action 全部退役（开发机，2026-08-27）

- 新建并发布 `job.runtime_collections` v6，输出 `job.roles` 与 `job.programs`，均使用 `string_list + union`。角色不再直接合并调度器的 `mgmt` 标签，而是从已验证的节点成员关系按节点名前缀派生；程序仅接收仍属于活动节点成员关系的程序指标，避免陈旧 series 污染当前作业。
- 数组任务的程序指标使用展示 ID，而节点关系还会保留内部 ID。运行时消费者本来就会同时读取这两个候选身份并合并集合；双读现在采用相同语义，将命中同一平台作业的两组原始样本聚合后只比较一次。该逻辑有单元测试覆盖，直接身份策略下未解析、拒绝和字段冲突均为 0。
- 发布前同步归档后的真实双读为 344/344 一致。定义发布快照 ID 为 165，运行预览读取 v6：599 条原始样本归并为 407 条稳定记录，192 个重复身份全部按集合并集合并，拒绝冲突为 0；首次显式物化写入 407 条。
- 旧 action 按三批退役：先删除 `cluster_info` / `cluster_state` 的 4 个，再删除 `gpu_info` 的 2 个，最后删除 `program_info` 的 2 个。每批均强制同步模板、执行归档并双读；结果依次为 348/348、339/339、339/339 一致。收尾时遇到 31 个作业批量新增和 3 个程序切换，显式物化与同轮归档追平后为 365/365 一致；字段差异、平台缺失和来源冲突均为 0。
- 四条保留查询均不再写入 `job.roles` 或 `job.programs`；完成该阶段时每条还保留 GPU 身份、进程名、来源、观测时间和 `touch` 等 6 个动作，其中进程名随后在下一批继续迁移。两个平台变量的 `generated_by` 已改为 `job.runtime_collections → 对应字段 → job_monitoring.current`；作业监控菜单、列配置和列表格式未改变。

### GPU 进程名集合 action 全部退役（开发机，2026-08-27）

- 四条旧 action 中，`cluster_info`、`cluster_state`、`program_info` 的来源查询均没有 `process` 标签，实际为空写入；只有 `gpu_info` 从 `node_ext_slurm_job_gpu_allocation_info` 产生 GPU 进程名。该字段是普通字符串集合，不依赖 GPU UUID/序号的复合映射。
- 新建并发布 `job.gpu_process_collection` v2，使用瞬时 GPU 分配指标，并通过当前调度信息过滤已结束作业；2 个同作业重复样本按 `union` 解决。发布运行预览为 44 条原始样本、42 条稳定记录，未解析、拒绝和冲突均为 0。
- 先删除三条无有效标签的 action，显式物化与同轮归档后双读 41/41 一致；再删除 `gpu_info` 的最后一条有效 action，最终仍为 41/41 一致，字段差异、平台缺失和来源冲突均为 0。`job.gpu_process_names.generated_by` 已切换到新定义，页面展示格式不变。
- 本轮同时修复 Slurm 数组汇总占位 ID：`父ID_[任务表达式]` 不是具体任务，不再作为未解析身份阻断全部定义刷新。运行预览会单独报告 `ignored_array_summaries`；真实样本 `212594_[21]`、`212595_[0]` 被忽略后，8 条依赖身份定义恢复物化，作业归档恢复成功。

### GPU 设备身份 action 全部退役（开发机，2026-08-28）

- 原始 GPU 分配指标只稳定提供 UUID，GPU 序号来自 `node_ext_gpu_info`。新增并发布 `job.gpu_device_identity` v4，以 `cluster + instance + uuid` 关联 GPU 信息，再按 `cluster + job_id` 过滤当前调度作业，分别输出 `job.gpu_uuids` 和 `job.gpu_indexes`，两个字段均采用 `string_list + union`。
- 发布校验约为 82 条样本、39 个作业，重复设备样本全部由集合并集解决，拒绝、转换失败和字段冲突均为 0。兼容映射不再把 UUID 直接写入 `job.gpu_identity`，避免与旧序号值合并成同一个列表。
- 消费层会先同步两个稳定命名空间，再把 `job.gpu_identity` 规范为序号列表；只有没有序号时才回退 UUID。该规则同时覆盖实时响应、归档读取和归档写入，开发机抽查 44 个 GPU 作业时序号与 UUID 均完整，兼容列表混合数为 0。
- 四条旧 `collect_device_identity` 按无效来源和最终有效 GPU 来源分批移除，每批均同步模板、物化并双读。删除后的最终归档处理 2 个集群、372 个作业并成功完成；同轮实时门禁中 `job.gpu_indexes` 与 `job.gpu_uuids` 均为 39/39 一致，差异、双方缺失、身份歧义和冲突均为 0。
- 指标模板与平台变量聚合规则中的旧设备身份 action 引用均已清零；`job.gpu_identity.generated_by` 已切换为 `job.gpu_device_identity → job.gpu_indexes → job_monitoring.current`。前端继续使用现有 GPU 序号列和 UUID/序号展示切换，没有新增菜单、列或格式变更。

### 作业来源集合执行语义收口（开发机，2026-08-28）

- `job.sources` 不是单纯的 Prometheus 业务字段。六个 `add_source` 分别表示调度骨架、节点分配、GPU、程序和详情查询是否实际参与本轮作业聚合；程序查询还从真实 `source` 标签收集 `local_process`、`sleep_only`、`local_script` 等细分类别。
- 后端会用来源集合排除只有陈旧节点程序指标的残留作业；归档记录类型也会按详情来源判断是否属于运行时估算记录，并为仍活跃作业保留既有详情来源。因此不能用独立定义的周期性结果替代这些同轮执行事实，也不能删除全部来源 writer。
- PromQL 检查确认 `cluster_info`、`cluster_state` 和 `gpu_info` 在 `max by` 后均不包含 `source` 标签，对应 3 个 `collect_from_label` 从未产生值；只有 `program_info` 明确保留该标签。本轮仅删除这 3 个空 action，保留程序标签收集和全部 6 个 `add_source`。
- 删除后同步指标模板与平台变量投影并完成同轮归档：2 个集群共处理 373 个活动作业。瀚海 22 的来源覆盖随活动作业数从 215 降至 212，各主要来源同步减少 3；瀚海 25 从 162 降至 161，各主要来源同步减少 1，没有出现空来源记录或额外来源丢失。配置诊断继续为 `ok`、0 error、0 warning。
- 结论是将 `job.sources` 明确保留在执行层，不创建伪造同轮参与关系的指标定义。该字段本来不在默认页面展示，本轮没有前端菜单、列或格式变化。

### 作业执行详情 action 全部退役（开发机，2026-08-28）

- 直接预览 `node_ext_slurm_job_local_info` 得到 497 条原始样本：`account`、`stdout`、`stderr` 的真实覆盖均为 0；命令候选覆盖 497/497，目录候选覆盖 466/497。当前旧 PromQL 同样没有保留前三个标签，因此对应 action 一直为空操作。
- 新建并发布 `job.execution_details` v3（发布快照 ID 174），在 PromQL 中用嵌套 `label_replace` 保持旧候选优先级，并按 `cluster + job_id` 对活动调度作业每作业选取一条详情记录，输出 `job.command` 和 `job.workdir`。敏感字段已显式确认，定义只保留当前结果，失效窗口 180 秒。
- 首次双读 218 个作业时出现 1 个正在切换命令的瞬时时序差异；旧归档与定义在同一采集轮次追平后，两个字段均为 218/218 一致。发布绑定后，瀚海 22 的稳定键与旧别名各覆盖 183 条且差异 0，瀚海 25 各覆盖 110 条且差异 0。
- 先移除 `account/stdout/stderr` 三个空 action，同轮双读仍为两个字段 217/217 一致；再移除命令和目录两个有效 action。最终显式物化 219 条，归档后两个字段均为 219/219 一致，差异、双方缺失和来源冲突均为 0。
- `job.command` / `job.workdir.generated_by` 已切换到新定义；另外三个字段标记为当前来源不可用，不再展示虚假的聚合 action 血缘。详情查询仍执行并只承担作业可见性、观测时间和来源 provenance，未整组删除。
- 归档继续同时兼容稳定键与旧别名，并为活动作业保留已有详情；前端详情抽屉、用户首页、归档分析的候选字段与展示格式均无需调整。

### 实时数值字段第一批收口（开发机，2026-08-28）

- 定义投影、归档白名单和双读比较已补齐 `job.cpu_usage_cores`、`job.memory_bytes`、`job.read_bps`、`job.write_bps`、`job.processes`、`job.gpu_memory_bytes`、`job.gpu_processes`。投影只在旧类型数值为 0 时补充，迁移期间继续保持旧 writer 优先。
- 建立 7 个实时数值定义：CPU、读写速率使用与旧管线相同的 5 分钟 rate 和按作业跨节点求和；普通进程与 GPU 进程按作业求和；内存采用 cgroup 优先、RSS 兜底；GPU 显存采用作业 GPU 显存优先、进程显存兜底。
- `job.runtime_gpu_processes` 连续两轮双读分别为 41/41、42/42 精确一致，随后发布 v3（快照 ID 181）并绑定当前作业消费者。删除旧 `set_field` writer、同步模板、显式物化和归档后仍为 42/42 一致，差异和双方缺失均为 0。
- 只读双读新增 `baseline=legacy_query`：定义查询和完整旧作业聚合管线共享同一个 Prometheus `time`，再按集群与作业身份执行数值规范化和精确比较。默认评价点落后当前时间 30 秒，避免最新抓取样本在两组请求之间迟到入库造成假差异；也可显式传入 RFC3339 `evaluation_time` 重放。
- 6 个连续数值定义在稳定窗口下连续两轮全部精确一致：CPU、读、写、普通进程、内存均为 242/242，GPU 显存分别为 42/42、43/43；差异、平台缺失和原始冲突均为 0。定义均发布为 v3（快照 ID 185、187、189、191、193、195），绑定 `job_monitoring.current` 后物化成功。
- CPU 1 个、内存 2 个、读写各 1 个、普通进程 1 个、GPU 显存 2 个，共 8 个旧类型字段 writer 已从活动模板和平台变量聚合规则中移除；对应 `generated_by` 已切换到新定义，查询仍保留 `touch` 及其他执行层职责。显式刷新 6 条定义后，归档任务成功处理 2 个集群、384 个作业；两个集群的六个稳定字段与现有展示别名差异均为 0，配置诊断 0 错误、0 警告。
- 前端字段键、菜单、列、单位和格式化器均未改变；本批只替换字段生成来源。

### 告警消费者只读影响审计（开发机，2026-08-28）

- 新增 `GET /api/v1/alert-rules/impact`，递归解析“告警规则 → 直接平台变量 → 派生字段输入 → 稳定作业字段 → 指标定义”。接口只读取配置、最新样本状态和关系，不执行规则、不更新告警状态，也不发送通知。
- 当前共 8 条规则，其中 4 条与作业字段有关（含 1 条已禁用规则）：CPU 极值规则读取 `job.cpu_usage_percent`；持续超额/闲置规则读取 `job.health`；窗口闲置规则读取 `job_currents` 与 `job_history_samples.health`。另外 4 条调度器、节点和 GPFS 规则与本轮作业字段迁移无关。
- CPU 利用率递归落到 `job.runtime_cpu` 与 `job.allocated_cpu`；健康状态还依赖 `job.scheduler_info`、`job.allocated_gpu`、`job.gpu_device_identity`、`job.runtime_gpu_memory` 和 `job.runtime_gpu_processes`，GPU 利用率继续由现有运行时后处理计算；窗口规则另依赖 `job.elapsed_seconds` 与 `job.node_membership`。
- 真实审计结果为 `legacy_dependency_rules=0`、`rules_requiring_consumer_switch=0`。现有作业告警本来就读取作业监控投影后重新计算并采样的派生字段，归档窗口规则读取同一投影写入的历史健康样本，因此本批无需改动告警执行器或通知配置。
- 修正告警链路中 5 个过时血缘声明：`job.state`、`job.nodes`、`job.allocated_cpu_cores`、`job.allocated_gpu_count`、`job.elapsed_seconds` 的 `generated_by` 已从退役 aggregation action 改为相应发布定义。该变更只影响配置说明和影响分析，不改变字段值。
- 现有“告警规则”页面顶部已接入只读“作业字段影响”面板，展示规则总数、作业相关规则、旧 writer 依赖和需要切换数；展开规则可查看直接变量、派生层、稳定字段、发布定义、运行阶段和最新样本时间。未新增菜单，也未改变规则编辑、执行、状态或通知行为；影响接口异常时只提示审计暂不可用，不阻塞原规则列表。

### 节点健康消费者只读影响审计（开发机，2026-08-28）

- 新增 `GET /api/v1/metric-templates/node-health-impact`，只读展开“节点健康模板 → 集群绑定 → 展示列 → 平台变量/模板直写 PromQL/专用运行时来源 → 查询与缓存阶段”。接口不执行 PromQL、不刷新 Redis 缓存，也不改变节点健康或告警状态。
- 开发机当前有 2 套启用的 `node_health_table` 模板，分别通过 2 条启用绑定作用于 `hanhai22` 和 `hanhai25`；共配置 63 个列实例，未发现缺失变量、运行类型不匹配或无来源列。
- 首轮审计时，44 个列实例（每个集群 22 个）已经使用 `node_ext.*` 平台变量；2 个“运行作业”列由 `job_current` 专用运行时来源提供，属于应保留的执行层关系。另有 17 个列实例仍在模板内直接保存 PromQL，覆盖 9 种调度器字段：状态、状态标记、CPU 已分配/总量、内存已分配/总量、GPU 已分配/总量和 GRES；`hanhai25` 没有 GPU 已分配列，因此为 8 个，`hanhai22` 为 9 个。
- 另有 13 个 `node.*` 旧 exporter 平台变量未被当前两套节点健康模板引用。它们与当前使用的 `node_ext.*` 变量属于不同 exporter 来源，本轮只列为未使用诊断，尚未验证其他引用与真实数据前不删除。
- 建立 9 个 `node.scheduler.*` 候选变量，对应上述 9 种模板直写字段。双读期间候选保持禁用、隐藏且不采历史；候选带 `migration_group=node_health_scheduler`，便于审计和门禁识别。
- 新增 `GET /api/v1/metric-templates/node-health-impact/compare` 同时间点双读门禁。它在默认落后当前时间 30 秒的同一个 Prometheus `time` 上分别执行模板直写查询和候选查询，按已登记节点 hostname 比较数值或排序后的标签集合；只返回比对结果，不写样本或缓存。
- 连续两轮真实双读结果一致：`hanhai22` 的 9 项全部精确，状态/CPU/内存各覆盖 179 个节点，GPU 已分配 20、GPU 总量和 GRES 各 21，差异和双向缺失均为 0；`hanhai25` 的 7 项有数据字段全部精确，状态/CPU/内存各 91、GPU 总量和 GRES 各 4，差异和双向缺失均为 0。
- `hanhai25` 的状态标记在新旧同查询下均无当前数据，单独分类为 `no_data`，不伪装为精确样本；GPU 已分配候选同样为 0 条，而当前模板本来没有该列，分类为 `candidate_only`。因此后续切换保持现有展示范围：`hanhai22` 切 9 列，`hanhai25` 只切已有 8 列，不新增 GPU 已分配列。
- 门禁通过后已启用 9 个变量，并把两套模板的 17 个直写 PromQL 列全部改为 `variable_key`：`hanhai22` 切换 9 列，`hanhai25` 切换原有 8 列且未新增 GPU 已分配列。影响审计现为平台变量列 61、专用运行时来源列 2、直写查询 0、无效列 0、待切换列 0。
- 变量解析新增 `preserve_template_presentation`，本批继续采用模板原有标题、单位、类型、分类和顺序；缓存签名新增 `variable_key` 与 `value_label`，来源切换会生成新 Redis key，不会误用旧来源缓存。
- 切换后真实节点表保持 `hanhai22` 32 列/179 行、`hanhai25` 31 列/91 行。调度器列标题、单位和类型与切换前一致；有数据字段覆盖仍分别为 179/20/21 与 91/4，`hanhai25` 状态标记仍为自然 0 数据，所有调度器列错误数均为 0，随后请求命中新签名缓存。
- 新增 `GET /api/v1/metric-templates/node-health-impact/legacy-variables`，对当前模板未引用的旧 `node.*` 变量分别执行数据库反向引用扫描和两集群独立 PromQL 查询。接口只读，不复用节点表投影，不写缓存、样本或变量状态；存量平台变量样本单独展示，并明确标为不能证明原始来源的共享投影。
- 两轮审计均确认 13 个旧变量在指标模板、其他平台变量、告警、调度任务和数据源配置中的引用数为 0，最新身份样本和历史样本也均为 0。`hanhai25` 的 13 条旧查询全部无数据；`hanhai22` 有 12 条仍有数据，CPU/内存/网络/磁盘各覆盖 179 个节点，Load1 覆盖 177，GPU 两项各 21，出风温度 75，整机功耗 49/50。
- 旧 `node.health.status` 使用宽泛的 `up{cluster=...}`，两轮分别返回 1170/1176 个序列，仅归一到 179 个登记节点并含 7 个未匹配序列；它不能直接等同于当前 `node_ext_exporter_collector_up`，后续必须单独收窄语义。只有 `node.ipmi_cpu_temperature_celsius` 在两个集群都无原始数据，因此目前唯一分类为 `retirement_candidate_no_source_data`；其余 12 个分类为 `unreferenced_source_has_data`，本轮均未禁用或删除。
- `node.ipmi_cpu_temperature_celsius` 已在配置中执行可逆禁用。禁用后开发机 `platform_variable_sampling` 于 09:12:29–09:12:51 完成一个 60 秒采样周期，状态为 `success`、本轮 `errors=0`；复审仍为消费者引用 0、最新身份 0、历史样本 0，且两个集群原始查询均无数据。配置尚未删除，必要时可直接重新启用。
- 新增 `GET /api/v1/metric-templates/node-health-impact/legacy-variables/compare`，将其余 12 个旧变量与对应 `node_ext.*` 在同一个 Prometheus `time` 上独立查询，按登记 hostname 聚合并逐节点精确比较，同时报告绝对/相对差值和双向覆盖缺口；接口只读，不写缓存、样本或变量状态。
- 2026-08-30 09:11:44 的真实门禁中，`hanhai25` 的 12 个旧查询均无数据，而对应新查询均有数据，全部分类为 `legacy_no_data_current_data`，无查询错误。`hanhai22` 的在线状态在 179 个节点上数值一致，但旧宽泛 `up` 返回 1193 条序列、新 collector 查询返回 181 条，仍明确标记 `exact_requires_query_narrowing`，不能据此直接退役。
- `hanhai22` 其余 11 对均存在精确值或覆盖差异：CPU/内存/Load1、网络、GPU、IPMI 功耗/出风温度及磁盘 IOPS 的匹配节点值并非全量精确；Load1 新侧多覆盖 2 个节点，IPMI 新侧分别多覆盖 119/81 个节点。该结果证明两套 exporter 的窗口、聚合或采集覆盖仍有语义差异，本轮不禁用、不删除这 11 个旧变量。
- 双读响应现为每对映射返回 `difference_class`，按查询结构将待解释项拆为：CPU/网络 3 对 `raw_rate_vs_precomputed`、内存 1 对 `raw_formula_vs_precomputed`、GPU 2 对 `parallel_gauge_source`、磁盘 IOPS 2 对 `parallel_counter_rate`、Load1 1 对 `parallel_gauge_and_coverage`、IPMI 2 对 `sensor_selector_and_coverage`。该分类只是诊断维度，不会降低精确比较标准或自动允许退役。
- 新增 `GET /api/v1/metric-templates/node-health-impact/legacy-variables/rate-semantics`，专门审计 CPU 与网络收发三项。接口在同一评价时刻读取旧5分钟公式、新 exporter 预计算值，并用新侧原始 counter 分别重建2/5/15分钟窗口；CPU 聚合 counter 会按 `node_ext_node_cpu_online_cores` 归一化。接口同时查询底层样本年龄，只读且不写缓存、样本或变量状态。
- 2026-08-30 09:35:00 的真实结果无查询错误：新原始 counter 在 `hanhai22` 三项均覆盖179个登记节点，在 `hanhai25` 均覆盖91个节点。`hanhai22` 旧 CPU/网络样本年龄约为0.35–59.66秒，新预计算样本约为0.64–29.97秒，确认两侧底层抓取节奏不同；`hanhai25` 旧侧继续无数据，新侧年龄约0.15–37.61秒。
- 三个测试窗口都不能精确重建预计算值：`hanhai22` CPU 的2/5/15分钟重建分别有144/151/160个节点不一致；网络收发在三个窗口下均为179/179不一致。`hanhai25` CPU仅分别1/1/0个节点碰巧一致，网络仍为91/91不一致。固定窗口之间的平均/最大差值也会随方向和流量尖峰显著变化，因此不能通过猜测窗口或设置容差把旧5分钟 rate 当作新预计算指标的等价值，本轮三项继续保持启用。
- 新增 `GET /api/v1/metric-templates/node-health-impact/legacy-variables/memory-semantics`，在同一评价时刻验证旧内存公式、新预计算比例以及新 exporter 的三种候选原始字段公式，并检查 `used_bytes = total_bytes - available_bytes`。接口复用逐节点精确比较，不设置浮点容差，也不写任何运行状态。
- 2026-08-30 09:43:27 的真实结果证明新字段血缘明确：`used_bytes / total_bytes * 100` 与 `node_ext_node_memory_usage_ratio * 100` 在 `hanhai22` 179/179、`hanhai25` 91/91 节点完全精确；`used_bytes = total_bytes - available_bytes` 同样两集群全量精确。直接采用 `1 - available/total` 仅因浮点运算顺序产生约 `10^-15` 的差异，严格门禁仍如实标记为不精确；`total-free-buffers-cached` 则是真正不同的内存口径。
- `hanhai22` 旧 available/total 与新预计算值在179个节点上仍全部瞬时不一致，平均绝对差0.0797个百分点、最大5.5461个百分点；旧字段样本年龄约0–60秒，新字段约0–30秒。`hanhai25` 旧来源继续无数据，新侧91个节点完整。结论是字段公式语义相同但两套 exporter 异步抓取；严格精确值门禁未通过时，旧 `node.memory_usage_percent` 先保持启用，等待人工确认。
- 经人工确认该内存误差可接受且新字段公式、单位和覆盖均已验证后，`node.memory_usage_percent` 于2026-08-30 09:50:29执行可逆禁用；现用 `node_ext.memory_usage_percent` 保持启用，节点健康消费者本来已引用新变量，前端无需切换。旧变量复审仍为引用0、最新/历史样本0，09:53:11–09:53:32的首轮自然采样成功，`errors=0`，失败计数未增加；旧配置未删除。
- 新增 `GET /api/v1/metric-templates/node-health-impact/legacy-variables/gauge-semantics`，Load1按hostname比较，GPU利用率和温度则按 `hostname + lowercase(uuid_without_GPU_prefix)` 逐卡比较，避免旧UUID无前缀、新UUID带 `GPU-` 前缀导致假缺失；接口同时报告序列、身份重复、双向缺失和底层样本年龄，全程只读。
- 2026-08-30 09:54:22的真实结果无查询错误。`hanhai22` 旧 Load1 实际只命中 `ce_node_load1` 的177个计算节点，新 `node_ext_node_load1` 覆盖179个节点，新增的2个是旧侧未覆盖的登录节点；共同177个节点中11个精确、166个瞬时不同，平均绝对差0.7256、最大16.89。`hanhai25` 旧侧无数据，新侧覆盖91个节点。
- GPU规范化身份后，`hanhai22` 利用率和温度两侧均为168张卡，身份168/168完全对应，重复、未匹配和双向缺失均为0；利用率148张精确、20张不同，平均差2.2262个百分点、最大100个百分点，温度127张精确、41张不同，平均差0.5833℃、最大11℃。旧GPU样本年龄约19–71秒，新侧约15–42秒，证明设备身份和单位正确但瞬时抓取不同步。`hanhai25` 旧GPU无数据，新侧完整覆盖4节点32张卡。Load1和两项GPU旧变量本轮继续保持启用。
- 新增 `GET /api/v1/metric-templates/node-health-impact/legacy-variables/disk-semantics`，分别对读写IOPS执行旧查询、当前新查询及“只排除新侧额外 `nvme.*p[0-9]+` 分区”的2/5/15分钟重建。该选择器保留旧侧登录节点已有的 `md126p*`，不会把所有分区一刀切；接口报告覆盖、抓取年龄和三组精确差异，不修改现用查询。
- 2026-08-30 10:00:32 的真实结果无查询错误。`hanhai22` 旧磁盘counter年龄约0–60秒，新侧约0–30秒；旧侧192条原始序列，新侧893条，新增主要来自 `nvme0n1p1–p5`。当前读IOPS为156节点精确、23节点不同，平均差1.4957、最大187.9208 IOPS；排除NVMe分区并保持5分钟窗口后仍为156/23，但平均差降至0.2101、最大26.5458，说明分区重复累计是重要但不是唯一差异。
- 写IOPS当前为179/179节点不精确；排除NVMe分区后的2/5/15分钟仍全部不精确，5分钟平均差6.1362、最大738.9259 IOPS。`hanhai25` 旧侧继续无数据，新侧91节点完整；排除分区也会实质改变现用值。磁盘两项因此不改查询、不禁用旧变量。
- 新增 `GET /api/v1/metric-templates/node-health-impact/legacy-variables/ipmi-semantics`，在同一评价时刻按hostname比较IPMI整机功耗和出风温度，并分别报告实际传感器名、节点集合、逐节点值差及抓取年龄；接口只读，不写缓存、样本或变量状态。传感器门禁接受实测且语义明确的功耗名 `Total_Power` / `Sys_Total_Power` 和出风温度名 `Outlet_Temp` / `Sys_Outlet_Temp`，其他命名会单独标记。
- 2026-08-30 10:10:57 的正式门禁无查询错误。`hanhai22` 功耗旧侧60节点、新侧178节点，出风温度旧侧96节点、新侧178节点；两项均为新侧覆盖扩张且 `missing_in_current=0`，实际传感器名均通过门禁。旧、新抓取年龄都分布在约0–297秒，但重叠节点并非全量精确：功耗43/60不同，平均绝对差39.8333W、最大630W；出风温度49/96不同，平均绝对差0.6979℃、最大13℃。
- `hanhai25` 两个旧来源均无数据，新功耗/出风温度分别覆盖84节点，传感器为 `Total_Power` / `Sys_Outlet_Temp`，无选择器污染。新侧覆盖不回退且传感器语义明确，但 `hanhai22` 严格值门禁未通过；该差异先作为人工决策项保留，不以自动容差放行。
- 用户确认可接受上述IPMI异步值差并采用新指标后，旧 `node.ipmi_power_watts` 和 `node.ipmi_outlet_temperature_celsius` 于2026-08-30 10:18:05执行可逆禁用；现用两个 `node_ext.*` 变量仍启用，消费者本来已使用新变量。复审为两项旧变量引用0、最新身份0、历史样本0；10:20:04–10:20:25的首轮完整自然采样成功，`samples=2386`、`errors=0`，任务失败计数保持269。旧配置和查询均保留，可通过重新启用回退。
- 13个未引用旧节点变量现已阶段性收口：IPMI CPU温度、在线状态、内存使用率、IPMI功耗、IPMI出风温度共5项可逆禁用；CPU使用率、网络收发、Load1、GPU利用率/温度、磁盘读写IOPS共8项继续启用。禁用项均保持配置级回退，保留项均记录了严格值或覆盖门禁未通过的证据，不执行物理删除。
- 新增 `GET /api/v1/monitor-definitions/source-catalog/duplicate-impact`，以当前发布快照和配置投影为准，对完全相同PromQL进一步比较数据源、值类型/单位、主体身份、提取转换、输出稳定键、下游消费者及最新/历史存量。接口覆盖定义—定义和变量—变量两类重复，全程只读，不修改定义、绑定、样本或消费者。
- 实时目录现为127条来源（26条指标定义、101条既有查询），实际有5组相同查询。`job.array_info` 与 `job.identity_resolution` 虽查询和输出字段相同，但前者唯一身份为集群+稳定作业ID，后者还纳入数组父ID/任务ID，并分别服务当前作业消费者和9个下游定义，因此按 `keep_separate_identity` 保留。`gpfs.pdisk.ok.alert` 按恢复组/物理盘身份供告警使用，`gpfs.table.pdisk.ok` 按集群身份提取，同样不能合并。
- GPFS读写和集群GPU利用率三组的数据源、值契约、身份及提取规则均一致，只是稳定输出键不同。GPFS备用键继续保持 `cache_only`。2026-09-09 起，GPU页面消费者统一引用 `gpu.cluster.usage_percent`；`job.cluster.gpu_usage_percent` 仅作为兼容别名保留，不再写最新值或历史。
- `gpfs.pdisk.read_bps` 与 `gpfs.pdisk.write_bps` 已执行可逆禁用，集群读写主键保持启用，页面变量键、标题、单位和格式均未改变。10:38:43–10:39:05的首轮自然采样成功，`samples=1868`、`errors=0`，任务失败计数保持269；两项备用配置仍保留以便回退。
- GPU兼容变量 `job.cluster.gpu_usage_percent` 通过 `source_variable_key=gpu.cluster.usage_percent` 声明权威来源，并设置为 `history_enabled=false`、`latest_enabled=false`、`cache_only=true`。共享来源解析仍拒绝自引用、嵌套引用、缺失/禁用来源和非PromQL来源；配置诊断同时拒绝兼容别名成为独立持久化写入者。
- 双集群真实预览中，共享历史变量与展示变量逐项精确：`hanhai22` 同轮为30.5536%，`hanhai25` 为0%。10:56:55–10:57:20的首次到期自然采样成功，`samples=2383`、`errors=0`、失败计数保持269；历史键下H22/H25最新时间分别推进到10:56:56/10:57:11，原有滚动历史继续保留，未迁移或改写既有记录。移除 `source_variable_key` 即可立刻回到保留的本地查询。
- 来源目录把该历史键标为 `shared_variable`，不再当作独立重复查询；已禁用/未发布来源也不计入运行时重复。活动重复组由5组收敛为2组，只剩已确认必须按不同身份保留的作业数组定义组和GPFS物理盘告警/表格组；共享来源审计状态为 `active_shared_source`。
- 宽泛 `up` 的标签审计确认 `hanhai22` 当前混有 20 类 scrape job。旧节点 exporter 的稳定范围为计算节点 `job="node-hanhai22"` 和两个登录节点 `job="hanhai22-01/02"`，因此旧在线查询已收窄为 `max by (instance) (up{cluster="$cluster",job=~"node-$cluster|$cluster-[0-9]+"})`，不再把 IPMI、GPU、Slurm 和新 exporter 等任务混入节点在线语义。
- 收窄后在 09:20:06、09:21:17 两个历史评价点连续得到 `hanhai22` 179/179 节点精确一致，差异和双向缺失均为 0，查询收窄待办也归零；`hanhai25` 继续为旧侧无数据、新侧 91 个节点有数据，查询错误为 0。门禁通过后，`node.health.status` 于 09:22:46 执行可逆禁用，消费者引用和存量样本仍均为 0，配置未删除。随后调度器从一次后端重启遗留的运行租约自动恢复，09:25:47–09:26:14 的首轮自然采样成功完成，`samples=6294`、`errors=0`，未增加任务失败计数。

## 下一步

- 阶段 A–E 总览已按当前实现重新校准。现有作业当前/归档、作业告警和节点健康消费者的待切换数均为 0；没有下一批遗漏的业务消费者。
- 真正剩余的是环境或保留项：外部异构采集器真实验证、8 个未通过严格值/覆盖门禁而继续启用的旧节点变量、同轮执行层来源/活性语义、2 组身份不同的重复查询，以及独立审批的生产部署。
- 已提供 `GET /api/v1/monitor-definitions/migration-status`，把作业 writer、告警、节点健康、旧节点变量和重复来源的现有只读门禁聚合为机器可读状态；开发机真实结果为业务待切换0，且不改变运行路径、前端菜单、字段键、单位或格式。
- 指标定义页面已建立前端自动化测试基线，5个组件级用例覆盖预览、校验阻断、关系影响、发布和恢复草稿，全部API使用mock；`pnpm test` 5/5及生产构建通过。下一步生成统一开发机收尾验收报告，不再新增字段迁移批次。
- 统一开发机验收脚本已执行，16项全部通过；`hanhai22`/`hanhai25` 当前作业分别230/162，当前归档记录5,948/3,573，配置诊断0错误0警告，关键自然任务当前无错误。详细证据见 `platform-parameters-dev-acceptance-2026-08-30.md`，开发机字段迁移清单至此关闭。
- 调度骨架、GPU/程序集合、命令、目录和标准输出/错误等详情字段仍不整组删除；`job.sources`、`job.observed_at` 和 `touch` 继续留在执行层。
- `job.health` 等派生字段留在计算层，不作为原始 Prometheus 映射。

每一批均先定义稳定字段、配置原始映射、执行真实预览和双读，再切换消费者。
