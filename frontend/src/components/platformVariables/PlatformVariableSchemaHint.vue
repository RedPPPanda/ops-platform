<template>
  <div v-if="activeKindSchema" class="schema-hint">
    <div class="schema-hint-title">
      <span>{{ activeKindSchema.label }}</span>
      <el-tag size="small" effect="plain">schema</el-tag>
    </div>
    <p v-if="activeKindSchema.description" class="schema-hint-text">{{ activeKindSchema.description }}</p>
    <div class="schema-field-tags">
      <el-tag
        v-for="field in activeKindRequiredFields"
        :key="field.key"
        size="small"
        :type="schemaFieldFilled(field.key) ? 'success' : schemaValidationLevel(field) === 'blocking' ? 'warning' : 'info'"
        effect="light"
      >
        {{ field.label }}{{ schemaValidationLevel(field) === 'diagnostic' ? ' / 诊断' : '' }}
      </el-tag>
    </div>
  </div>
</template>

<script setup lang="ts">
import type {
  PlatformVariableFieldSchema,
  PlatformVariableKindSchema,
} from '../../api/platformVariables'

defineProps<{
  activeKindRequiredFields: PlatformVariableFieldSchema[]
  activeKindSchema: PlatformVariableKindSchema | null
  schemaFieldFilled: (path: string) => boolean
  schemaValidationLevel: (field: { required?: boolean; validation_level?: string }) => string
}>()
</script>

<style scoped>
.schema-hint {
  margin: 4px 0 14px;
  padding: 10px 12px;
  border: 1px solid #d9ecff;
  border-radius: 6px;
  background: #f5faff;
}

.schema-hint-title {
  display: flex;
  align-items: center;
  gap: 8px;
  color: #303133;
  font-weight: 650;
}

.schema-hint-text {
  margin: 6px 0 0;
  color: #606266;
  font-size: 13px;
  line-height: 1.5;
}

.schema-field-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 8px;
}
</style>
