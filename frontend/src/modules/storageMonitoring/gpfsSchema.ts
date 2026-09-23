import type { MonitoringPanelGroup, MonitoringTableColumn, MonitoringTemplateBlock } from '../../api/metricTemplates'

// This is the environment-neutral GPFS page structure. It deliberately
// contains no runtime query, variable or data-source binding.
export function createGPFSProviderUISchema(): MonitoringPanelGroup {
  return {
    type: 'storage_panel',
    title: '存储和文件系统监控',
    description: '展示 GPFS 集群吞吐、IOPS、容量和文件系统运行情况',
    blocks: [
      ...gpfsTrendBlocks(),
      gpfsStoragePoolBlock(),
      gpfsQuotaBlock(),
      gpfsPdiskBlock(),
    ],
  }
}

function gpfsTrendBlocks(): MonitoringTemplateBlock[] {
  return [
    { key: 'gpfs_read_bps', title: '读吞吐', unit: 'MB/s', series_label: '服务端总量', type: 'line_chart', display_type: 'line_chart' },
    { key: 'gpfs_write_bps', title: '写吞吐', unit: 'MB/s', series_label: '服务端总量', type: 'line_chart', display_type: 'line_chart' },
    { key: 'gpfs_overall_bps', title: '总吞吐', unit: 'MB/s', type: 'line_chart', display_type: 'line_chart' },
    { key: 'gpfs_read_iops', title: '读 IOPS', unit: 'IOPS', type: 'line_chart', display_type: 'line_chart' },
    { key: 'gpfs_write_iops', title: '写 IOPS', unit: 'IOPS', type: 'line_chart', display_type: 'line_chart' },
    { key: 'gpfs_overall_iops', title: '总 IOPS', unit: 'IOPS', type: 'line_chart', display_type: 'line_chart' },
    { key: 'gpfs_pool_data_usage', title: 'Data 使用率', type: 'line_chart', display_type: 'line_chart' },
    { key: 'gpfs_pool_metadata_usage', title: 'Meta 使用率', type: 'line_chart', display_type: 'line_chart' },
    { key: 'gpfs_pool_data_free', title: 'Data 可用量', type: 'line_chart', display_type: 'line_chart' },
    { key: 'gpfs_pool_metadata_free', title: 'Meta 可用量', type: 'line_chart', display_type: 'line_chart' },
  ]
}

function gpfsStoragePoolBlock(): MonitoringTemplateBlock {
  return {
    key: 'gpfs_storage_pools',
    title: 'GPFS Storage Pool 容量',
    description: '按文件系统和存储池展示数据区与元数据区的容量、使用量和可用量',
    type: 'table',
    display_type: 'table',
    row_key: ['filesystem', 'pool'],
    page_size: 20,
    page_sizes: [10, 20, 50, 100],
    columns: [
      labelColumn('filesystem', '文件系统'),
      labelColumn('pool', 'Pool'),
      metricColumn('data_usage_ratio', 'Data 使用率', 'ratio_percent'),
      metricColumn('data_total_bytes', 'Data 总量', 'bytes'),
      metricColumn('data_used_bytes', 'Data 已用', 'bytes'),
      metricColumn('data_free_bytes', 'Data 可用', 'bytes'),
      metricColumn('metadata_usage_ratio', 'Meta 使用率', 'ratio_percent'),
      metricColumn('metadata_total_bytes', 'Meta 总量', 'bytes'),
      metricColumn('metadata_used_bytes', 'Meta 已用', 'bytes'),
      metricColumn('metadata_free_bytes', 'Meta 可用', 'bytes'),
    ],
  }
}

function gpfsQuotaBlock(): MonitoringTemplateBlock {
  return {
    key: 'gpfs_quota_usage',
    title: 'GPFS 用户配额',
    description: '展示文件系统、Fileset 和用户的容量及文件数配额使用情况',
    type: 'table',
    display_type: 'table',
    row_key: ['filesystem', 'fileset', 'object_name'],
    min_uid: 1000,
    uid_field: 'object_id',
    page_size: 50,
    page_sizes: [20, 50, 100, 200],
    columns: [
      labelColumn('filesystem', '文件系统', 100),
      labelColumn('fileset', 'Fileset', 100),
      labelColumn('object_name', '用户', 140),
      labelColumn('object_id', 'UID', 100),
      metricColumn('block_usage_bytes', '容量已用', 'bytes', 120),
      metricColumn('block_quota_bytes', '容量软配额', 'bytes', 120),
      metricColumn('block_limit_bytes', '容量硬限额', 'bytes', 120),
      computedRatioColumn('block_usage_ratio', '容量使用率', 'block_usage_bytes', 'block_limit_bytes', 120),
      metricColumn('files_usage', '文件数已用', 'integer', 120),
      metricColumn('files_quota', '文件数软配额', 'integer', 130),
      metricColumn('files_limit', '文件数硬限额', 'integer', 130),
      computedRatioColumn('files_usage_ratio', '文件数使用率', 'files_usage', 'files_limit', 130),
    ],
  }
}

function gpfsPdiskBlock(): MonitoringTemplateBlock {
  return {
    key: 'gpfs_pdisk_status',
    title: 'GPFS 物理盘状态',
    description: '展示恢复组和物理盘的容量、可用空间、错误及运行状态',
    type: 'table',
    display_type: 'table',
    row_key: ['recovery_group', 'pdisk'],
    page_size: 50,
    page_sizes: [20, 50, 100, 200],
    columns: [
      labelColumn('recovery_group', 'Recovery Group'),
      labelColumn('pdisk', 'Pdisk'),
      labelColumn('state', '状态'),
      labelColumn('health_state', '健康'),
      metricColumn('capacity_bytes', '容量', 'bytes'),
      metricColumn('free_bytes', '可用', 'bytes'),
      {
        key: 'errors_total',
        title: '错误',
        source: 'computed',
        compute: 'sum',
        fields: ['io_errors', 'media_errors', 'checksum_errors', 'path_errors', 'timeout_errors'],
        format: 'number',
        sortable: true,
      },
      labelColumn('server', 'Server'),
      labelColumn('location', 'Location'),
      labelColumn('state_info', '说明'),
    ],
  }
}

export function mergeGPFSProviderRuntime(runtimeGroups: MonitoringPanelGroup[]): MonitoringPanelGroup {
  const schema = createGPFSProviderUISchema()
  const runtimeBlocks = runtimeGroups.flatMap((group) => group.blocks || [])
  const runtimeByKey = new Map(runtimeBlocks.map((block) => [block.key, block]))
  const schemaKeys = new Set(schema.blocks.map((block) => block.key))

  return {
    ...schema,
    title: runtimeGroups[0]?.title || schema.title,
    description: runtimeGroups[0]?.description || schema.description,
    blocks: [
      ...schema.blocks.map((block) => mergeGPFSBlock(block, runtimeByKey.get(block.key))),
      ...runtimeBlocks.filter((block) => !schemaKeys.has(block.key)),
    ],
  }
}

function mergeGPFSBlock(schemaBlock: MonitoringTemplateBlock, runtimeBlock: MonitoringTemplateBlock | undefined): MonitoringTemplateBlock {
  if (!runtimeBlock) return schemaBlock
  return {
    ...schemaBlock,
    ...runtimeBlock,
    type: runtimeBlock.type || schemaBlock.type,
    display_type: runtimeBlock.display_type || runtimeBlock.type || schemaBlock.display_type || schemaBlock.type,
    columns: runtimeBlock.columns?.length ? runtimeBlock.columns : schemaBlock.columns,
  }
}

function labelColumn(key: string, title: string, min_width?: number): MonitoringTableColumn {
  return { key, title, source: 'label', label: key, format: 'text', sortable: true, min_width }
}

function metricColumn(key: string, title: string, format: string, min_width?: number): MonitoringTableColumn {
  return { key, title, source: 'metric', query: key, format, sortable: true, min_width }
}

function computedRatioColumn(key: string, title: string, numerator: string, denominator: string, min_width: number): MonitoringTableColumn {
  return {
    key,
    title,
    source: 'computed',
    compute: 'ratio',
    numerator,
    denominator,
    format: 'ratio_percent',
    sortable: true,
    min_width,
  }
}
