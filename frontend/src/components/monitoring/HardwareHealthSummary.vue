<template>
  <section class="panel panel-body hardware-health-summary" :class="{ 'hardware-health-summary--compact': compact }">
    <div class="panel-title-row">
      <div class="panel-title">硬件健康</div>
      <el-tag :type="statusType(effectiveSummary.status)">{{ statusText(effectiveSummary.status) }}</el-tag>
    </div>
    <div v-if="effectiveSummary.reasons.length" class="health-reasons">
      <span v-for="reason in effectiveSummary.reasons" :key="reason">{{ reason }}</span>
    </div>
    <div class="health-grid">
      <div v-for="category in categoryItems" :key="category.key" class="health-card">
        <div class="health-card__header">
          <strong>{{ category.label }}</strong>
          <el-tag size="small" :type="statusType(category.value.status)">{{ statusText(category.value.status) }}</el-tag>
        </div>
        <div v-if="category.value.items.length" class="health-items">
          <div v-for="item in category.value.items" :key="item.key" class="health-item">
            <span>{{ item.title || item.key }}</span>
            <strong>{{ evidenceValue(item) }}</strong>
          </div>
        </div>
        <div v-else class="muted">{{ category.value.message || '未采集' }}</div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { HardwareHealthEvidence, HardwareHealthGroup, HardwareHealthSummary } from '../../api/assets'
import { formatNumber } from '../../utils/format'

const props = withDefaults(defineProps<{ summary?: HardwareHealthSummary; compact?: boolean }>(), { compact: false })

const labels: Record<string, string> = {
  thermal_power: '温度与电源',
  gpu: 'GPU',
  edac: 'ECC / EDAC',
  pcie: 'PCIe',
  disk: '磁盘',
  high_speed_network: '高速网络',
}

const emptyGroup = (): HardwareHealthGroup => ({ status: 'unavailable', items: [], message: '未采集' })
const effectiveSummary = computed<HardwareHealthSummary>(() => props.summary || {
  status: 'unavailable',
  reasons: ['当前节点未接入硬件监控数据'],
  evidence: [],
  categories: Object.fromEntries(Object.keys(labels).map((key) => [key, emptyGroup()])),
})
const categoryItems = computed(() => Object.keys(labels).map((key) => ({
  key,
  label: labels[key],
  value: effectiveSummary.value.categories?.[key] || emptyGroup(),
})))

function statusText(value?: string) {
  const map: Record<string, string> = {
    normal: '正常',
    warning: '警告',
    critical: '严重',
    unknown: '未知',
    no_data: '暂无数据',
    unavailable: '未采集',
  }
  return map[value || ''] || '未知'
}

function statusType(value?: string): 'success' | 'warning' | 'danger' | 'info' {
  if (value === 'normal') return 'success'
  if (value === 'warning') return 'warning'
  if (value === 'critical') return 'danger'
  return 'info'
}

function evidenceValue(item: HardwareHealthEvidence) {
  if (item.value === undefined || item.value === null || !Number.isFinite(item.value)) return item.message || statusText(item.status)
  return `${formatNumber(item.value, 2)}${item.unit ? ` ${item.unit}` : ''}`
}
</script>

<style scoped>
.panel-title-row,
.health-card__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.hardware-health-summary--compact {
  margin: 0;
  border: 0;
  border-radius: 0;
  background: transparent;
  box-shadow: none;
  padding: 0;
}

.panel-title {
  color: var(--ops-text);
  font-size: 15px;
  font-weight: 650;
}

.health-reasons {
  display: grid;
  gap: 4px;
  margin-top: 10px;
  color: var(--ops-text-muted);
  font-size: 13px;
}

.health-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
  margin-top: 14px;
}

.health-card {
  min-height: 90px;
  border: 1px solid var(--ops-border);
  border-radius: 8px;
  padding: 10px;
}

.health-card__header strong {
  color: var(--ops-text);
  font-size: 13px;
}

.health-items {
  display: grid;
  gap: 5px;
  margin-top: 10px;
}

.health-item {
  display: flex;
  justify-content: space-between;
  gap: 8px;
  color: var(--ops-text-muted);
  font-size: 12px;
}

.health-item strong {
  color: var(--ops-text);
  text-align: right;
}

.muted {
  margin-top: 12px;
  color: var(--ops-text-muted);
  font-size: 12px;
}

@media (max-width: 900px) {
  .health-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}

@media (max-width: 560px) {
  .health-grid { grid-template-columns: 1fr; }
}
</style>
