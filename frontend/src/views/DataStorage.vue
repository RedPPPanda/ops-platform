<template>
  <div class="page">
    <div class="page-header">
      <div><h1 class="page-title">数据存储</h1><p class="page-subtitle">查看数据库容量，并配置低侵入的增量文件归档。</p></div>
      <el-button :loading="loading" @click="load">刷新</el-button>
    </div>
    <div class="summary-grid">
      <el-card><el-statistic title="数据库总大小" :value="formatBytes(overview?.database_size_bytes || 0)" /></el-card>
      <el-card><el-statistic title="估算总记录数" :value="overview?.estimated_rows || 0" group-separator="," /></el-card>
      <el-card><el-statistic title="数据表数量" :value="overview?.tables.length || 0" /></el-card>
    </div>
    <el-card class="section-card">
      <template #header><span>增量文件归档</span></template>
      <el-form :model="form" label-width="110px" class="archive-form">
        <el-form-item label="启用"><el-switch v-model="form.enabled" /></el-form-item>
        <el-form-item label="保存路径"><el-input v-model="form.path" placeholder="/var/lib/ops-platform/data-archive" /></el-form-item>
        <el-form-item label="同步间隔"><el-input-number v-model="form.interval_seconds" :min="60" :max="604800" :step="3600" /><span class="hint">秒</span></el-form-item>
        <el-form-item label="单批记录"><el-input-number v-model="form.batch_size" :min="100" :max="10000" :step="100" /></el-form-item>
        <el-form-item label="单次上限"><el-input-number v-model="form.max_rows_per_run" :min="1000" :max="1000000" :step="10000" /><span class="hint">避免首次归档造成持续高负载</span></el-form-item>
        <el-form-item><el-button type="primary" :loading="saving" @click="save">保存配置</el-button><el-button :loading="running" @click="runNow">立即同步</el-button></el-form-item>
      </el-form>
      <el-descriptions :column="2" border>
        <el-descriptions-item label="最近状态">{{ overview?.archive.last_status || '-' }}</el-descriptions-item>
        <el-descriptions-item label="最近完成">{{ formatTime(overview?.archive.last_finished_at) }}</el-descriptions-item>
        <el-descriptions-item label="最近结果" :span="2">{{ overview?.archive.last_message || '-' }}</el-descriptions-item>
      </el-descriptions>
    </el-card>
    <el-card class="section-card">
      <template #header><span>数据表占用（记录数为 PostgreSQL 统计估算值）</span></template>
      <el-table :data="overview?.tables || []" border size="small" max-height="560">
        <el-table-column prop="name" label="数据表" min-width="220" />
        <el-table-column prop="estimated_rows" label="估算记录数" sortable><template #default="{ row }">{{ Number(row.estimated_rows).toLocaleString() }}</template></el-table-column>
        <el-table-column prop="size_bytes" label="占用空间" sortable><template #default="{ row }">{{ formatBytes(row.size_bytes) }}</template></el-table-column>
      </el-table>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { getDataStorageOverview, runDataArchiveNow, updateDataArchiveConfig, type DataStorageOverview } from '../api/dataStorage'

const overview = ref<DataStorageOverview>(); const loading = ref(false); const saving = ref(false); const running = ref(false)
const form = reactive({ enabled: false, path: '/var/lib/ops-platform/data-archive', interval_seconds: 3600, batch_size: 2000, max_rows_per_run: 50000 })
async function load() { loading.value = true; try { overview.value = await getDataStorageOverview(); Object.assign(form, overview.value.archive) } finally { loading.value = false } }
async function save() { saving.value = true; try { await updateDataArchiveConfig(form); ElMessage.success('配置已保存'); await load() } catch { ElMessage.error('保存失败') } finally { saving.value = false } }
async function runNow() { running.value = true; try { const result = await runDataArchiveNow(); ElMessage.success(result.message || '同步完成'); await load() } catch { ElMessage.error('同步失败') } finally { running.value = false } }
function formatBytes(value: number) { if (!value) return '0 B'; const units = ['B','KB','MB','GB','TB']; const index = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1); return `${(value / 1024 ** index).toFixed(index ? 2 : 0)} ${units[index]}` }
function formatTime(value?: string) { return value ? new Date(value).toLocaleString() : '-' }
onMounted(load)
</script>

<style scoped>
.summary-grid{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:16px}.section-card{margin-top:16px}.archive-form{max-width:760px}.hint{margin-left:8px;color:var(--el-text-color-secondary)}@media(max-width:900px){.summary-grid{grid-template-columns:1fr}}
</style>
