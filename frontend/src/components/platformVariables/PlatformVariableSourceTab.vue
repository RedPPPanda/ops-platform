<template>
  <div class="form-grid">
    <el-form-item label="参数来源">
      <el-select v-model="lifecycle.sourceType" @change="syncLifecycleToForm">
        <el-option v-for="item in sourceTypeOptions" :key="item.value" :label="item.label" :value="item.value" />
      </el-select>
    </el-form-item>
    <el-form-item label="运行类型">
      <el-select v-model="lifecycle.runtimeType" filterable @change="syncLifecycleToForm">
        <el-option v-for="item in runtimeTypeOptions" :key="item.value" :label="item.label" :value="item.value" />
      </el-select>
    </el-form-item>
    <el-form-item label="对象类型">
      <el-input v-model="lifecycle.subjectType" placeholder="job/node/cluster" @input="syncLifecycleToForm" />
    </el-form-item>
  </div>
  <el-form-item v-if="lifecycle.sourceType === 'promql'" label="PromQL">
    <el-input v-model="lifecycle.query" type="textarea" :rows="3" placeholder="输入 PromQL 后点击预览，用样本标签配置提取规则" @input="syncLifecycleToForm" />
  </el-form-item>
  <PlatformVariableSampleMapper
    v-if="lifecycle.sourceType === 'promql'"
    :add-lifecycle-dimension="addLifecycleDimension"
    :mapping-error="mappingError"
    :mapping-label-rows="mappingLabelRows"
    :mapping-message="mappingMessage"
    :mapping-previewing="mappingPreviewing"
    :mapping-samples="mappingSamples"
    :run-mapping-preview="runMappingPreview"
    :set-lifecycle-node-key="setLifecycleNodeKey"
    :set-lifecycle-subject-key="setLifecycleSubjectKey"
    :set-lifecycle-value-path="setLifecycleValuePath"
  />
  <div v-if="lifecycle.sourceType === 'transform'" class="form-grid">
    <el-form-item label="输入参数">
      <el-input v-model="lifecycle.inputsText" type="textarea" :rows="4" placeholder='[{"key":"job.cpu","alias":"cpu","required":true}]' @input="syncLifecycleToForm" />
    </el-form-item>
    <el-form-item label="转换规则">
      <el-input v-model="lifecycle.transformRuleText" type="textarea" :rows="4" placeholder='{"value":"cpu / allocated_cpu * 100"}' @input="syncLifecycleToForm" />
    </el-form-item>
  </div>
  <div v-if="lifecycle.parameterKind === 'aggregation_rule'" class="form-grid">
    <el-form-item label="Kind">
      <el-input v-model="lifecycle.kind" placeholder="cpu/info/gpu" @input="syncLifecycleToForm" />
    </el-form-item>
    <el-form-item label="聚合动作">
      <el-input v-model="lifecycle.actionsText" type="textarea" :rows="4" placeholder='[{"op":"set_field","target":"cpu"}]' @input="syncLifecycleToForm" />
    </el-form-item>
  </div>
</template>

<script setup lang="ts">
import type {
  PlatformVariablePreviewSample,
  PlatformVariableSchemaOption,
} from '../../api/platformVariables'
import type { VariableLifecycleForm } from '../../modules/platformVariables/types'
import PlatformVariableSampleMapper from './PlatformVariableSampleMapper.vue'

interface MappingLabelRow {
  label: string
  value: string
}

defineProps<{
  addLifecycleDimension: (label: string) => void
  lifecycle: VariableLifecycleForm
  mappingError: boolean
  mappingLabelRows: MappingLabelRow[]
  mappingMessage: string
  mappingPreviewing: boolean
  mappingSamples: PlatformVariablePreviewSample[]
  runMappingPreview: () => void
  runtimeTypeOptions: PlatformVariableSchemaOption[]
  setLifecycleNodeKey: (label: string) => void
  setLifecycleSubjectKey: (label: string) => void
  setLifecycleValuePath: (path: string) => void
  sourceTypeOptions: PlatformVariableSchemaOption[]
  syncLifecycleToForm: () => void
}>()
</script>

<style scoped>
.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 16px;
}

@media (max-width: 760px) {
  .form-grid {
    grid-template-columns: 1fr;
  }
}
</style>
