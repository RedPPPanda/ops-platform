<template>
  <div class="monitor-grid">
    <div class="monitor-card danger">
      <span>离线节点</span>
      <strong>{{ monitoring?.offline_nodes.length ?? 0 }}</strong>
    </div>
    <div class="monitor-card warning">
      <span>疑似异常</span>
      <strong>{{ monitoring?.stale_nodes.length ?? 0 }}</strong>
    </div>
    <div class="monitor-card neutral">
      <span>状态未知</span>
      <strong>{{ monitoring?.unknown_nodes.length ?? 0 }}</strong>
    </div>
    <div class="monitor-card warning">
      <span>观测过旧</span>
      <strong>{{ monitoring?.old_observed_nodes.length ?? 0 }}</strong>
    </div>
    <div class="monitor-card danger">
      <span>指标告警</span>
      <strong>{{ monitoring?.metric_alerts.length ?? 0 }}</strong>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { ClusterMonitoringSummary } from '../../api/assets'

defineProps<{
  monitoring: ClusterMonitoringSummary | null
}>()
</script>

<style scoped>
.monitor-grid {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 12px;
}

.monitor-card {
  min-width: 0;
  min-height: 86px;
  display: flex;
  flex-direction: column;
  justify-content: center;
  border: 1px solid var(--ops-border);
  border-radius: var(--ops-radius);
  padding: 14px;
  background: var(--ops-surface-muted);
}

.monitor-card span {
  display: block;
  color: var(--ops-text-muted);
  font-size: 13px;
}

.monitor-card strong {
  display: block;
  margin-top: 8px;
  color: var(--ops-text);
  font-size: 26px;
  line-height: 1;
  white-space: nowrap;
}

.monitor-card.danger strong {
  color: var(--ops-danger);
}

.monitor-card.warning strong {
  color: var(--ops-warning);
}

.monitor-card.neutral strong {
  color: var(--ops-text-muted);
}

@media (max-width: 900px) {
  .monitor-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
