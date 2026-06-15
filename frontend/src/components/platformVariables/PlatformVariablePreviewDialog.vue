<template>
  <el-dialog :model-value="visible" title="变量预览" width="min(980px, 96vw)" @update:model-value="emit('update:visible', $event)">
    <div v-if="previewTarget" class="variable-explain">
      <div class="explain-title">{{ previewTarget.key }} 生命周期</div>
      <div class="explain-text">{{ variableSourceDescription(previewTarget) }}</div>
      <div class="lifecycle-summary">
        <div v-for="item in variableLifecycleItems(previewTarget)" :key="item.label" class="lifecycle-summary-item">
          <span>{{ item.label }}</span>
          <strong>{{ item.value }}</strong>
        </div>
      </div>

      <el-tabs :model-value="previewDetailTab" class="preview-detail-tabs" @update:model-value="emit('update:previewDetailTab', String($event))">
        <el-tab-pane label="配置项" name="config">
          <div class="config-list">
            <div v-for="item in configExplainItems(previewTarget)" :key="item.key" class="config-item">
              <span class="config-key">{{ item.key }}</span>
              <span class="config-value">{{ item.value }}</span>
              <span class="config-help">{{ item.help }}</span>
            </div>
          </div>
        </el-tab-pane>
        <el-tab-pane label="原始定义" name="raw">
          <pre class="raw-config-json">{{ previewDefinitionJSON }}</pre>
        </el-tab-pane>
      </el-tabs>
    </div>
    <el-alert
      v-if="previewMessage"
      class="preview-message"
      :title="previewMessage"
      :type="previewError ? 'warning' : 'info'"
      show-icon
      :closable="false"
    />
    <div v-if="previewLineage.length" class="lineage-panel">
      <div class="explain-title">数据来源链路</div>
      <el-table :data="previewLineage" border size="small" max-height="260">
        <el-table-column prop="stage" label="阶段" width="130" />
        <el-table-column prop="title" label="名称" min-width="150" show-overflow-tooltip />
        <el-table-column prop="variable_key" label="变量" min-width="190" show-overflow-tooltip />
        <el-table-column prop="kind" label="Kind" width="130" show-overflow-tooltip />
        <el-table-column prop="field" label="字段" width="130" show-overflow-tooltip />
        <el-table-column prop="query" label="查询/规则" min-width="320" show-overflow-tooltip />
        <el-table-column prop="description" label="说明" min-width="260" show-overflow-tooltip />
      </el-table>
    </div>
    <div class="lineage-panel">
      <div class="explain-title">引用与影响</div>
      <el-table :data="previewReferences" v-loading="referencesLoading" border size="small" max-height="220">
        <el-table-column prop="source_type" label="来源" width="125">
          <template #default="{ row }">{{ referenceSourceText(row.source_type) }}</template>
        </el-table-column>
        <el-table-column prop="source_name" label="配置项" min-width="170" show-overflow-tooltip />
        <el-table-column prop="relation_type" label="关系" width="135">
          <template #default="{ row }">{{ referenceRelationText(row.relation_type) }}</template>
        </el-table-column>
        <el-table-column prop="path" label="配置路径" min-width="220" show-overflow-tooltip />
        <el-table-column prop="description" label="说明" min-width="240" show-overflow-tooltip />
      </el-table>
    </div>
    <div class="preview-toolbar">
      <el-select :model-value="previewClusterId" placeholder="选择集群" clearable filterable @update:model-value="emit('update:previewClusterId', numberValue($event))">
        <el-option v-for="item in clusters" :key="item.id" :label="item.name" :value="item.id" />
      </el-select>
      <el-input-number :model-value="previewLimit" :min="1" :max="200" controls-position="right" @update:model-value="emit('update:previewLimit', Number($event || 1))" />
      <el-button :loading="previewing" @click="emit('refresh')">刷新预览</el-button>
    </div>
    <el-table :data="previewSamples" v-loading="previewing" border>
      <el-table-column prop="subject_type" label="对象类型" width="110" />
      <el-table-column prop="subject_key" label="对象" min-width="180" show-overflow-tooltip />
      <el-table-column label="值" min-width="140">
        <template #default="{ row }">{{ previewValue(row) }}</template>
      </el-table-column>
      <el-table-column label="标签" min-width="260" show-overflow-tooltip>
        <template #default="{ row }">{{ JSON.stringify(row.labels || {}) }}</template>
      </el-table-column>
      <el-table-column label="观测时间" min-width="170">
        <template #default="{ row }">{{ formatTime(row.observed_at) }}</template>
      </el-table-column>
    </el-table>
  </el-dialog>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { ClusterItem } from '../../api/assets'
import type {
  PlatformVariableItem,
  PlatformVariableLineageItem,
  PlatformVariablePreviewSample,
  PlatformVariableReferenceItem,
} from '../../api/platformVariables'
import {
  configExplainItems,
  formatTime,
  previewValue,
  referenceRelationText,
  referenceSourceText,
  variableLifecycleItems,
  variableSourceDescription,
} from '../../modules/platformVariables/display'

const props = defineProps<{
  clusters: ClusterItem[]
  previewClusterId?: number
  previewDetailTab: string
  previewError: boolean
  previewing: boolean
  previewLimit: number
  previewLineage: PlatformVariableLineageItem[]
  previewMessage: string
  previewReferences: PlatformVariableReferenceItem[]
  previewSamples: PlatformVariablePreviewSample[]
  previewTarget: PlatformVariableItem | null
  referencesLoading: boolean
  visible: boolean
}>()

const emit = defineEmits<{
  refresh: []
  'update:previewClusterId': [value: number | undefined]
  'update:previewDetailTab': [value: string]
  'update:previewLimit': [value: number]
  'update:visible': [value: boolean]
}>()

const previewDefinitionJSON = computed(() => {
  const item = props.previewTarget
  if (!item) return '{}'
  return JSON.stringify(
    {
      key: item.key,
      name: item.name,
      source_type: item.source_type,
      value_type: item.value_type,
      scope_type: item.scope_type,
      data_source_key: item.data_source?.definition_key || item.data_source_key,
      metric_template_key: item.metric_template?.definition_key || item.metric_template_key,
      unit: item.unit,
      managed_by: item.managed_by,
      category: item.category,
      visibility: item.visibility,
      editable: true,
      lock_fields: item.lock_fields || {},
      dimensions: item.dimensions || {},
      config: item.config || {},
      refresh_seconds: item.refresh_seconds,
      retention_seconds: item.retention_seconds,
      priority: item.priority,
      enabled: item.enabled,
      description: item.description,
    },
    null,
    2,
  )
})

function numberValue(value: unknown) {
  const next = Number(value)
  return Number.isFinite(next) ? next : undefined
}
</script>

<style scoped>
.preview-toolbar {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 12px;
}

.preview-toolbar .el-select {
  width: 160px;
}

.variable-explain {
  border: 1px solid #e4e7ed;
  border-radius: 8px;
  padding: 12px;
  margin-bottom: 12px;
  background: #fafafa;
}

.explain-title {
  font-weight: 600;
  margin-bottom: 6px;
}

.explain-text {
  color: #606266;
  line-height: 1.6;
  margin-bottom: 10px;
}

.lifecycle-summary {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  margin-bottom: 12px;
}

.lifecycle-summary-item {
  display: grid;
  grid-template-columns: 74px minmax(0, 1fr);
  gap: 8px;
  align-items: center;
  min-height: 42px;
  padding: 8px 10px;
  border: 1px solid #e4e7ed;
  border-radius: 6px;
  background: #fff;
  font-size: 13px;
}

.lifecycle-summary-item span {
  color: #909399;
  line-height: 1.35;
}

.lifecycle-summary-item strong {
  color: #303133;
  font-weight: 500;
  line-height: 1.35;
  overflow-wrap: anywhere;
}

.preview-detail-tabs {
  margin-top: 4px;
}

.config-list {
  display: grid;
  gap: 6px;
}

.config-item {
  display: grid;
  grid-template-columns: 150px minmax(160px, 1fr) minmax(220px, 1.6fr);
  gap: 10px;
  align-items: start;
  font-size: 13px;
}

.config-key {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  color: #303133;
}

.config-value {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  color: #409eff;
  overflow-wrap: anywhere;
}

.config-help {
  color: #606266;
  line-height: 1.5;
}

.preview-message {
  margin-bottom: 12px;
}

.lineage-panel {
  margin-bottom: 12px;
}

.raw-config-json {
  max-height: 360px;
  margin: 0;
  padding: 10px 12px;
  overflow: auto;
  border: 1px solid #e4e7ed;
  border-radius: 6px;
  background: #fff;
  color: #303133;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 12px;
  line-height: 1.5;
  white-space: pre;
}

@media (max-width: 760px) {
  .lifecycle-summary,
  .config-item {
    grid-template-columns: 1fr;
  }
}
</style>
