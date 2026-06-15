<template>
  <div class="form-grid">
    <el-form-item label="对象主键">
      <el-input v-model="lifecycle.subjectKey" placeholder="labels.job_id / {{labels.job_id}}" @input="syncLifecycleToForm" />
    </el-form-item>
    <el-form-item label="取值">
      <el-input v-model="lifecycle.valuePath" placeholder="value / labels.job_id / field name" @input="syncLifecycleToForm" />
    </el-form-item>
    <el-form-item label="字段">
      <el-input v-model="lifecycle.field" placeholder="job_id / cpu_usage" @input="syncLifecycleToForm" />
    </el-form-item>
    <el-form-item label="节点主键">
      <el-input v-model="lifecycle.nodeKey" placeholder="labels.instance|hostname" @input="syncLifecycleToForm" />
    </el-form-item>
  </div>
  <el-form-item label="维度映射">
    <el-input v-model="lifecycle.labelsText" type="textarea" :rows="4" placeholder='{"cluster":"labels.site","user":"labels.user"}' @input="syncLifecycleToForm" />
  </el-form-item>
  <el-form-item label="过滤规则">
    <el-input v-model="lifecycle.filtersText" type="textarea" :rows="3" placeholder='[{"label":"state","operator":"=","value":"RUNNING"}]' @input="syncLifecycleToForm" />
  </el-form-item>
</template>

<script setup lang="ts">
import type { VariableLifecycleForm } from '../../modules/platformVariables/types'

defineProps<{
  lifecycle: VariableLifecycleForm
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
