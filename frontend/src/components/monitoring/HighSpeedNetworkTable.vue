<template>
  <section class="panel panel-body high-speed-network-table" :class="{ 'high-speed-network-table--compact': compact }">
    <div class="panel-title">高速网络</div>
    <el-table :data="rows" border>
      <el-table-column prop="interface" label="Interface" min-width="130" />
      <el-table-column prop="port" label="Port" min-width="80" />
      <el-table-column prop="type" label="Type" min-width="110" />
      <el-table-column prop="link_state" label="Link State" min-width="110" />
      <el-table-column prop="speed" label="Speed" min-width="100" />
      <el-table-column prop="rdma_state" label="RDMA State" min-width="110" />
      <el-table-column prop="pfc" label="PFC" min-width="80" />
      <el-table-column prop="ecn" label="ECN" min-width="80" />
      <el-table-column prop="rx_tx" label="RX/TX" min-width="100" />
      <el-table-column prop="drops" label="Drops" min-width="90" />
      <el-table-column prop="errors" label="Errors" min-width="90" />
      <template #empty><el-empty description="未采集高速网络数据" :image-size="64" /></template>
    </el-table>
    <el-alert class="roce-note" title="RoCE 指标未接入" type="info" :closable="false" show-icon />
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { NodeMetricPanel } from '../../api/assets'

const props = withDefaults(defineProps<{ panels: NodeMetricPanel[]; compact?: boolean }>(), { compact: false })

const rows = computed(() => {
  const ibPanels = props.panels.filter((item) => item.key.toLowerCase().startsWith('ib_'))
  if (!ibPanels.length) return []
  const value = (prefix: string) => ibPanels.find((item) => item.key.toLowerCase().includes(prefix))
  const link = value('up')
  return [{
    interface: 'IB',
    port: '-',
    type: 'InfiniBand',
    link_state: link?.value === undefined ? '未采集' : link.value > 0 ? '在线' : '异常',
    speed: value('speed')?.value ?? '未采集',
    rdma_state: value('state')?.value ?? '未采集',
    pfc: '未采集',
    ecn: '未采集',
    rx_tx: '未采集',
    drops: '未采集',
    errors: '未采集',
  }]
})
</script>

<style scoped>
.panel-title {
  color: var(--ops-text);
  font-size: 15px;
  font-weight: 650;
  margin-bottom: 14px;
}

.smart-disk-table--compact,
.high-speed-network-table--compact {
  margin: 0;
  border: 0;
  border-radius: 0;
  background: transparent;
  box-shadow: none;
  padding: 0;
}

.roce-note {
  margin-top: 12px;
}
</style>
