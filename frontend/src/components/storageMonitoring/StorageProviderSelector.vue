<template>
  <div class="provider-selector">
    <span class="provider-label">存储系统</span>
    <el-radio-group :model-value="props.modelValue" size="small" @update:model-value="handleChange">
      <el-radio-button label="auto">Auto</el-radio-button>
      <el-radio-button v-for="provider in availableProviders" :key="provider.key" :label="provider.key">
        {{ provider.title }}
      </el-radio-button>
    </el-radio-group>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { storageProviders, type StorageProviderMode } from '../../modules/storageMonitoring/providers'

const props = defineProps<{
  modelValue: StorageProviderMode
}>()

const emit = defineEmits<{
  'update:modelValue': [value: StorageProviderMode]
}>()

const availableProviders = computed(() => storageProviders.filter((provider) => provider.enabled))

function handleChange(value: string | number | boolean) {
  if (typeof value !== 'string') return
  if (value === 'auto' || availableProviders.value.some((provider) => provider.key === value)) {
    emit('update:modelValue', value as StorageProviderMode)
  }
}
</script>

<style scoped>
.provider-selector {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  color: var(--ops-text-muted);
  font-size: 13px;
}

.provider-label {
  white-space: nowrap;
}
</style>
