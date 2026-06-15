import { computed, ref } from 'vue'
import { getClusters, type ClusterItem } from '../../api/assets'
import { getDataSources, type DataSourceItem } from '../../api/datasources'
import { getMetricTemplates, type MetricTemplateItem } from '../../api/metricTemplates'
import {
  getPlatformVariableSchema,
  type PlatformVariableSchema,
} from '../../api/platformVariables'
import {
  availabilityContextOptions as defaultAvailabilityContextOptions,
  categoryOptions as defaultCategoryOptions,
  parameterKindOptions as defaultParameterKindOptions,
  parameterRoleOptions as defaultParameterRoleOptions,
  runtimeTypeOptions as defaultRuntimeTypeOptions,
} from './options'

export function usePlatformVariableOptions() {
  const dataSources = ref<DataSourceItem[]>([])
  const templates = ref<MetricTemplateItem[]>([])
  const clusters = ref<ClusterItem[]>([])
  const variableSchema = ref<PlatformVariableSchema | null>(null)
  const previewClusterID = ref<number>()

  const sourceTypeOptions = computed(() => variableSchema.value?.source_types?.length ? variableSchema.value.source_types : [
    { label: 'Prometheus 查询', value: 'promql' },
    { label: '基于参数生成', value: 'transform' },
  ])
  const valueTypeOptions = computed(() => variableSchema.value?.value_types?.length ? variableSchema.value.value_types : [
    { label: '数值', value: 'number' },
    { label: '文本', value: 'string' },
    { label: '布尔', value: 'bool' },
    { label: '枚举', value: 'enum' },
    { label: '表格', value: 'table' },
    { label: '查询', value: 'query' },
  ])
  const categoryOptions = computed(() => variableSchema.value?.categories?.length ? variableSchema.value.categories : defaultCategoryOptions)
  const parameterKindOptions = computed(() => variableSchema.value?.parameter_kinds?.length ? variableSchema.value.parameter_kinds : defaultParameterKindOptions)
  const runtimeTypeOptions = computed(() => variableSchema.value?.runtime_types?.length ? variableSchema.value.runtime_types : defaultRuntimeTypeOptions)
  const parameterRoleOptions = computed(() => variableSchema.value?.parameter_roles?.length ? variableSchema.value.parameter_roles : defaultParameterRoleOptions)
  const availabilityScopeOptions = computed(() => variableSchema.value?.availability_scopes?.length ? variableSchema.value.availability_scopes : [
    { label: '全局', value: 'global' },
    { label: '对象域', value: 'subject' },
    { label: '集群内', value: 'cluster' },
    { label: '系统内部', value: 'internal' },
  ])
  const availabilityContextOptions = computed(() => variableSchema.value?.availability_contexts?.length ? variableSchema.value.availability_contexts : defaultAvailabilityContextOptions)
  const availabilityVisibilityOptions = computed(() => variableSchema.value?.availability_visibilities?.length ? variableSchema.value.availability_visibilities : [
    { label: '普通', value: 'normal' },
    { label: '高级', value: 'advanced' },
    { label: '内部', value: 'internal' },
  ])
  const formatterOptions = computed(() => variableSchema.value?.formatters?.length ? variableSchema.value.formatters : [
    { label: '字节', value: 'bytes' },
    { label: '百分比', value: 'percent' },
    { label: '整数', value: 'integer' },
    { label: '速率', value: 'rate' },
    { label: '列表', value: 'list' },
    { label: '时间', value: 'time' },
    { label: '时长', value: 'duration' },
  ])
  const onErrorOptions = computed(() => variableSchema.value?.on_error_strategies?.length ? variableSchema.value.on_error_strategies : [
    { label: '保留旧值', value: 'keep_last' },
    { label: '标记异常', value: 'mark_error' },
    { label: '丢弃样本', value: 'drop_sample' },
  ])

  async function loadOptions() {
    const [schemaRes, clusterRes, sourceRes, templateRes] = await Promise.allSettled([
      getPlatformVariableSchema(),
      getClusters({ page: 1, page_size: 200 }),
      getDataSources({ page: 1, page_size: 200 }),
      getMetricTemplates({ page: 1, page_size: 500 }),
    ])
    if (schemaRes.status === 'fulfilled') {
      variableSchema.value = schemaRes.value
    }
    clusters.value = clusterRes.status === 'fulfilled' ? clusterRes.value.items : []
    if (!previewClusterID.value && clusters.value.length > 0) {
      previewClusterID.value = clusters.value[0].id
    }
    dataSources.value = sourceRes.status === 'fulfilled' ? sourceRes.value.items : []
    templates.value = templateRes.status === 'fulfilled' ? templateRes.value.items : []
  }

  return {
    availabilityContextOptions,
    availabilityScopeOptions,
    availabilityVisibilityOptions,
    categoryOptions,
    clusters,
    dataSources,
    formatterOptions,
    loadOptions,
    onErrorOptions,
    parameterKindOptions,
    parameterRoleOptions,
    previewClusterID,
    runtimeTypeOptions,
    sourceTypeOptions,
    templates,
    valueTypeOptions,
    variableSchema,
  }
}
