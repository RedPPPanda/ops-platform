<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">缓存观测</h1>
        <p class="page-subtitle">Redis 运行态缓存</p>
      </div>
      <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
    </div>

    <div class="stat-grid">
      <div class="stat-card">
        <div class="stat-label">缓存键</div>
        <div class="stat-value">{{ items.length }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">总大小 KB</div>
        <div class="stat-value">{{ totalKB }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">状态</div>
        <div class="status-value">
          <el-tag :type="status === 'ok' ? 'success' : 'warning'">{{ status }}</el-tag>
        </div>
      </div>
      <div class="stat-card">
        <div class="stat-label">范围</div>
        <div class="stat-value small-value">{{ pattern }}</div>
      </div>
    </div>

    <section class="panel">
      <div class="table-toolbar cache-toolbar">
        <el-select v-model="kind" placeholder="缓存类型" clearable class="filter-select">
          <el-option label="集群状态" value="cluster_summary" />
          <el-option label="集群指标" value="cluster_metrics" />
          <el-option label="节点状态" value="node_status" />
          <el-option label="节点指标" value="node_metrics" />
        </el-select>
        <el-input-number v-model="limit" :min="20" :max="500" controls-position="right" />
      </div>
      <div class="panel-body">
        <el-table :data="filteredItems" v-loading="loading" border>
          <el-table-column prop="key" label="Key" min-width="230" />
          <el-table-column prop="purpose" label="用途" min-width="150" />
          <el-table-column prop="kind" label="类型" width="150" />
          <el-table-column label="TTL" width="100">
            <template #default="{ row }">{{ formatTTL(row.ttl_seconds) }}</template>
          </el-table-column>
          <el-table-column label="大小" width="100">
            <template #default="{ row }">{{ formatBytes(row.size_bytes) }}</template>
          </el-table-column>
          <el-table-column label="预览" min-width="280">
            <template #default="{ row }">
              <pre class="preview">{{ previewText(row) }}</pre>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { getCacheEntries, type CacheEntry } from '../api/system'

const loading = ref(false)
const items = ref<CacheEntry[]>([])
const status = ref('unknown')
const kind = ref('')
const limit = ref(100)
const pattern = computed(() => {
  if (!kind.value) return 'ops:*'
  if (kind.value === 'cluster_summary') return 'ops:cluster:summary:*'
  if (kind.value === 'cluster_metrics') return 'ops:cluster:metrics:*'
  if (kind.value === 'node_status') return 'ops:node:status:*'
  if (kind.value === 'node_metrics') return 'ops:node:metrics:*'
  return 'ops:*'
})

const filteredItems = computed(() => items.value)
const totalKB = computed(() => (items.value.reduce((sum, item) => sum + item.size_bytes, 0) / 1024).toFixed(1))

async function loadData() {
  loading.value = true
  try {
    const res = await getCacheEntries({ pattern: pattern.value, limit: limit.value })
    items.value = res.items
    status.value = res.status
  } catch (error) {
    ElMessage.error('加载缓存观测失败')
  } finally {
    loading.value = false
  }
}

function formatTTL(value: number) {
  if (value === -1) return '永久'
  if (value === -2) return '不存在'
  if (value < 60) return `${value}s`
  return `${Math.floor(value / 60)}m ${value % 60}s`
}

function formatBytes(value: number) {
  if (value < 1024) return `${value} B`
  return `${(value / 1024).toFixed(1)} KB`
}

function previewText(row: CacheEntry) {
  if (row.preview_text) return row.preview_text
  return JSON.stringify(row.preview || {}, null, 2)
}

watch([kind, limit], () => {
  loadData()
})

onMounted(loadData)
</script>

<style scoped>
.cache-toolbar {
  flex-wrap: wrap;
  justify-content: flex-start;
}

.filter-select {
  width: 180px;
}

.status-value {
  margin-top: 12px;
}

.small-value {
  font-size: 18px;
}

.preview {
  max-height: 120px;
  margin: 0;
  overflow: auto;
  color: var(--ops-text);
  font-size: 12px;
  line-height: 1.45;
  white-space: pre-wrap;
  word-break: break-word;
}
</style>
