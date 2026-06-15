export const categoryOptions = [
  { label: '作业', value: 'job' },
  { label: '节点', value: 'node' },
  { label: '集群', value: 'cluster' },
  { label: '存储', value: 'storage' },
  { label: 'GPU', value: 'gpu' },
  { label: '硬件', value: 'hardware' },
  { label: '用户', value: 'user' },
  { label: '监控', value: 'monitoring' },
  { label: '数据源', value: 'datasource' },
  { label: '调度器', value: 'scheduler' },
  { label: '派生', value: 'derived' },
  { label: '自定义', value: 'custom' },
]

export const parameterKindOptions = [
  { label: 'Prometheus 查询', value: 'metric_query' },
  { label: '对象身份', value: 'object_identity' },
  { label: '对象字段', value: 'object_field' },
  { label: '派生参数', value: 'derived' },
  { label: '聚合规则', value: 'aggregation_rule' },
  { label: '展示参数', value: 'display' },
  { label: 'Top 配置', value: 'top' },
  { label: '汇总配置', value: 'summary' },
  { label: '调度规则', value: 'scheduler_rule' },
  { label: '发现规则', value: 'discovery_rule' },
  { label: '常量', value: 'constant' },
]

export const runtimeTypeOptions = [
  { label: 'PromQL', value: 'promql' },
  { label: '转换参数', value: 'transform' },
  { label: '作业监控', value: 'job_monitoring' },
  { label: '节点健康', value: 'node_health' },
  { label: '数据源规则', value: 'datasource' },
  { label: '调度规则', value: 'scheduler' },
]

export const parameterRoleOptions = [
  { label: '身份', value: 'identity' },
  { label: '来源', value: 'source' },
  { label: '字段', value: 'field' },
  { label: '规则', value: 'rule' },
  { label: '汇总', value: 'summary' },
  { label: 'Top', value: 'top' },
  { label: '辅助', value: 'support' },
  { label: '配置', value: 'config' },
]

export const availabilityContextOptions = [
  { label: '作业监控', value: 'job_monitoring' },
  { label: '节点健康', value: 'node_health' },
  { label: '监控看板', value: 'dashboard' },
  { label: '告警', value: 'alert' },
  { label: '报表', value: 'report' },
  { label: '调度', value: 'scheduler' },
]

export const parameterViewOptions = [
  { label: '全部参数', value: 'all' },
  { label: '对象身份', value: 'identity' },
  { label: 'Prometheus 查询', value: 'metric_query' },
  { label: '对象字段', value: 'object_field' },
  { label: '派生参数', value: 'derived' },
  { label: '规则参数', value: 'rule' },
  { label: '可调用', value: 'callable' },
]
