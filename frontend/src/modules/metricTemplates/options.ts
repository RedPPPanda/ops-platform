export const templateTypeOptions = [
  { label: '集群面板', value: 'cluster_panel' },
  { label: '节点面板', value: 'node_panel' },
  { label: 'GPU/加速卡', value: 'gpu_panel' },
  { label: '硬件/IPMI', value: 'hardware_panel' },
  { label: '存储/文件系统', value: 'storage_panel' },
  { label: '作业调度', value: 'job_panel' },
  { label: '用户监控', value: 'user_panel' },
  { label: '自定义', value: 'custom' },
]

export const diagnoseScopeOptions = [
  { label: '集群', value: 'cluster' },
  { label: '节点', value: 'node' },
]

export function templateTypeLabel(value?: string) {
  const text = value || 'custom'
  if (text === 'node_health_table') return '节点健康列表'
  return templateTypeOptions.find((item) => item.value === text)?.label || text
}

export function defaultTemplateConfig(type: string) {
  if (type === 'node_health_table') {
    return { columns: [] }
  }
  return { title: templateTypeLabel(type), blocks: [] }
}
