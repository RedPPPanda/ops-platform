<template>
  <div class="sample-mapper">
    <div class="sample-mapper-header">
      <div>
        <strong>样本映射</strong>
        <p>先预览 Prometheus 样本，再从 labels/value/timestamp 中选择对象主键、变量值和维度。</p>
      </div>
      <el-button size="small" :loading="mappingPreviewing" @click="runMappingPreview">预览样本</el-button>
    </div>
    <el-alert
      v-if="mappingMessage"
      class="mapping-message"
      :title="mappingMessage"
      :type="mappingError ? 'warning' : 'info'"
      show-icon
      :closable="false"
    />
    <div v-if="mappingSamples.length" class="mapping-content">
      <div class="mapping-actions">
        <el-button size="small" @click="setLifecycleValuePath('value')">值使用 sample value</el-button>
        <el-button size="small" @click="setLifecycleValuePath('timestamp')">值使用 timestamp</el-button>
      </div>
      <el-table :data="mappingLabelRows" border size="small" max-height="280">
        <el-table-column prop="label" label="Label" min-width="150" />
        <el-table-column prop="value" label="示例值" min-width="180" show-overflow-tooltip />
        <el-table-column label="映射为" min-width="360">
          <template #default="{ row }">
            <el-button size="small" @click="setLifecycleSubjectKey(row.label)">对象主键</el-button>
            <el-button size="small" @click="setLifecycleValuePath(`labels.${row.label}`)">变量值</el-button>
            <el-button size="small" @click="setLifecycleNodeKey(row.label)">节点主键</el-button>
            <el-button size="small" @click="addLifecycleDimension(row.label)">维度</el-button>
          </template>
        </el-table-column>
      </el-table>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { PlatformVariablePreviewSample } from '../../api/platformVariables'

interface MappingLabelRow {
  label: string
  value: string
}

defineProps<{
  addLifecycleDimension: (label: string) => void
  mappingError: boolean
  mappingLabelRows: MappingLabelRow[]
  mappingMessage: string
  mappingPreviewing: boolean
  mappingSamples: PlatformVariablePreviewSample[]
  runMappingPreview: () => void
  setLifecycleNodeKey: (label: string) => void
  setLifecycleSubjectKey: (label: string) => void
  setLifecycleValuePath: (path: string) => void
}>()
</script>

<style scoped>
.sample-mapper {
  margin-bottom: 16px;
  padding: 12px;
  border: 1px solid #e4e7ed;
  border-radius: 8px;
  background: #fafafa;
}

.sample-mapper-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 10px;
}

.sample-mapper-header strong {
  display: block;
  margin-bottom: 3px;
  color: #303133;
}

.sample-mapper-header p {
  margin: 0;
  color: #606266;
  font-size: 13px;
  line-height: 1.5;
}

.mapping-message {
  margin-bottom: 10px;
}

.mapping-content {
  display: grid;
  gap: 10px;
}

.mapping-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
