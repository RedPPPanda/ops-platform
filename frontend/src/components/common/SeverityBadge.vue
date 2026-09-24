<template>
  <el-tag :type="severityTagType(severity)" :size="size" :title="rawTitle">
    {{ displayText }}
  </el-tag>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { normalizeAlertSeverity, severityTagType, severityText } from '../../modules/alertSeverity/display'

const props = withDefaults(defineProps<{
  severity: unknown
  size?: 'large' | 'default' | 'small'
}>(), { size: 'default' })

const rawTitle = computed(() => {
  const raw = String(props.severity || '').trim()
  return raw && !['info', 'warning', 'critical', 'warn', 'fatal'].includes(raw.toLowerCase()) ? `原始值：${raw}` : ''
})

const displayText = computed(() => {
  const raw = String(props.severity || '').trim()
  return normalizeAlertSeverity(raw) === 'unknown' && raw ? `未知（${raw}）` : severityText(raw)
})
</script>
