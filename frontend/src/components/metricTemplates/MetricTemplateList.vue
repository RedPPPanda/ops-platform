<template>
  <section class="panel">
    <div class="table-toolbar">
      <el-input v-model="keyword" placeholder="搜索模板" clearable class="search-input" @change="loadData" />
      <el-select v-model="templateType" placeholder="类型" clearable class="filter-select" @change="loadData">
        <el-option v-for="item in templateTypeOptions" :key="item.value" :label="item.label" :value="item.value" />
      </el-select>
    </div>
    <div class="panel-body">
      <el-alert
        v-if="templateConfigStatus && !templateConfigStatus.configured"
        class="config-alert"
        type="warning"
        title="未配置监控模板"
        :closable="false"
        show-icon
      >
        <template #default>
          当前监控模板定义源为配置文件，但 <code>{{ templateConfigStatus.directory }}</code> 下没有 JSON 配置文件。请添加模板配置后刷新页面。
        </template>
      </el-alert>
      <el-table :data="templates" v-loading="loading" border>
        <el-table-column type="expand" width="42">
          <template #default="{ row }">
            <div class="template-config-preview">
              <div class="preview-heading">{{ configItemSource(row.config) }}</div>
              <el-table :data="templateConfigItems(row.config)" size="small" border>
                <el-table-column prop="key" label="Key" width="150" sortable />
                <el-table-column prop="title" label="名称" width="150" sortable />
                <el-table-column prop="type" label="类型" width="100" sortable />
                <el-table-column prop="unit" label="单位" width="90" sortable />
                <el-table-column prop="query" label="查询语句" min-width="360" show-overflow-tooltip />
                <el-table-column prop="node_query" label="节点查询" min-width="360" show-overflow-tooltip />
                <el-table-column label="诊断" width="90" fixed="right">
                  <template #default="{ row: item }">
                    <el-button v-if="item.query && item.type !== 'table'" size="small" @click="openDiagnose(row, item)">测试</el-button>
                    <span v-else>-</span>
                  </template>
                </el-table-column>
              </el-table>
            </div>
          </template>
        </el-table-column>
        <el-table-column prop="name" label="名称" min-width="170" sortable />
        <el-table-column prop="type" label="类型" width="140" sortable>
          <template #default="{ row }">{{ templateTypeLabel(row.type) }}</template>
        </el-table-column>
        <el-table-column label="配置项" width="100" sortable :sort-method="templateColumnCountSortMethod">
          <template #default="{ row }">{{ templateColumnCount(row.config) }}</template>
        </el-table-column>
        <el-table-column prop="description" label="说明" min-width="180" sortable />
        <el-table-column prop="enabled" label="状态" width="90" sortable>
          <template #default="{ row }">
            <el-tag :type="row.enabled ? 'success' : 'info'">{{ row.enabled ? '启用' : '停用' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="170" fixed="right">
          <template #default="{ row }">
            <el-button size="small" @click="openTemplateEdit(row)">编辑</el-button>
            <el-button size="small" type="danger" @click="removeTemplate(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </div>
  </section>
</template>

<script setup lang="ts">
import type { ConfigStatus } from '../../api/assets'
import type { MetricTemplateItem } from '../../api/metricTemplates'
import {
  configItemSource,
  templateColumnCount,
  templateColumnCountSortMethod,
  templateConfigItems,
} from '../../modules/metricTemplates/display'
import { templateTypeLabel } from '../../modules/metricTemplates/options'
import type { TemplateConfigItem } from '../../modules/metricTemplates/types'

interface SelectOption {
  label: string
  value: string
}

const keyword = defineModel<string>('keyword', { required: true })
const templateType = defineModel<string>('templateType', { required: true })

defineProps<{
  loadData: () => void | Promise<void>
  loading: boolean
  openDiagnose: (template: MetricTemplateItem, item: TemplateConfigItem) => void
  openTemplateEdit: (item: MetricTemplateItem) => void
  removeTemplate: (item: MetricTemplateItem) => void
  templateConfigStatus: ConfigStatus | null
  templateTypeOptions: SelectOption[]
  templates: MetricTemplateItem[]
}>()
</script>

<style scoped>
.filter-select {
  width: 180px;
}

.config-alert {
  margin-bottom: 12px;
}

.config-alert code {
  font-family: var(--ops-font-mono, monospace);
}

.template-config-preview {
  padding: 10px 12px;
  background: var(--ops-surface-muted);
}

.preview-heading {
  margin-top: 12px;
  margin-bottom: 8px;
  color: var(--ops-text-muted);
  font-size: 13px;
}
</style>
