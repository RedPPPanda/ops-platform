<template>
  <div class="page">
    <div class="page-header">
      <div><h1 class="page-title">数据存储</h1><p class="page-subtitle">查看数据库容量，并配置低侵入的增量文件归档。</p></div>
      <el-button :loading="loading" @click="load">刷新</el-button>
    </div>
    <el-alert v-if="loadError" title="数据存储配置读取失败，当前启用状态未知" :description="loadError" type="error" show-icon :closable="false" />
    <el-alert v-if="overview?.diagnostics_error" title="数据库容量统计暂不可用" :description="overview.diagnostics_error" type="warning" show-icon :closable="false" />
    <el-alert v-if="overview?.archive_progress_error" title="归档进度暂不可用" :description="overview.archive_progress_error" type="warning" show-icon :closable="false" />
    <div class="summary-grid">
      <el-card><el-statistic title="数据库总大小" :value="overview?.database_size_bytes === undefined ? '暂不可用' : formatBytes(overview.database_size_bytes)" /></el-card>
      <el-card><el-statistic title="估算总记录数" :value="overview?.estimated_rows === undefined ? '暂不可用' : overview.estimated_rows" group-separator="," /></el-card>
      <el-card><el-statistic title="数据表数量" :value="overview?.tables === undefined ? '暂不可用' : overview.tables.length" /></el-card>
    </div>
    <el-card class="section-card">
      <template #header><span>增量文件归档</span></template>
      <el-form :model="form" label-width="110px" class="archive-form">
        <el-form-item label="启用">
          <el-switch v-if="configLoaded" v-model="form.enabled" />
          <el-tag v-else type="info">状态未知</el-tag>
        </el-form-item>
        <el-form-item label="保存路径"><el-input v-model="form.path" :disabled="!configLoaded" placeholder="/var/lib/ops-platform/data-archive" /></el-form-item>
        <el-form-item label="同步间隔"><el-input-number v-model="form.interval_seconds" :disabled="!configLoaded" :min="60" :max="604800" :step="3600" /><span class="hint">秒</span></el-form-item>
        <el-form-item label="单批记录"><el-input-number v-model="form.batch_size" :disabled="!configLoaded" :min="100" :max="10000" :step="100" /></el-form-item>
        <el-form-item label="单次上限"><el-input-number v-model="form.max_rows_per_run" :disabled="!configLoaded" :min="1000" :max="1000000" :step="10000" /><span class="hint">避免首次归档造成持续高负载</span></el-form-item>
        <el-form-item><el-button type="primary" :loading="saving" :disabled="!configLoaded" @click="save">保存配置</el-button><el-button :loading="running" :disabled="!configLoaded" @click="runNow">立即同步</el-button></el-form-item>
      </el-form>
      <el-descriptions :column="2" border>
        <el-descriptions-item label="最近状态">{{ overview?.archive.last_status || '-' }}</el-descriptions-item>
        <el-descriptions-item label="最近完成">{{ formatTime(overview?.archive.last_finished_at) }}</el-descriptions-item>
        <el-descriptions-item label="最近结果" :span="2">{{ overview?.archive.last_message || '-' }}</el-descriptions-item>
      </el-descriptions>
      <div v-if="overview?.archive_progress" class="archive-progress">
        <div class="progress-summary">
          <el-statistic title="已同步记录" :value="overview.archive_progress.synced_rows" group-separator="," />
          <el-statistic title="待同步记录" :value="overview.archive_progress.pending_rows" group-separator="," />
          <el-statistic title="归档文件量" :value="formatBytes(overview.archive_progress.archive_bytes)" />
          <el-statistic title="已追平数据表" :value="`${overview.archive_progress.tables_caught_up} / ${overview.archive_progress.tables_total}`" />
        </div>
        <el-progress :percentage="overview.archive_progress.progress_percent" :status="overview.archive_progress.pending_rows === 0 ? 'success' : undefined" />
        <div class="estimate-line">
          <span v-if="overview.archive_progress.pending_rows === 0">当前已追平数据库最新数据</span>
          <span v-else-if="overview.archive_progress.estimated_catch_up_at">
            预计还需 {{ overview.archive_progress.estimated_runs.toLocaleString() }} 轮，约在 {{ formatTime(overview.archive_progress.estimated_catch_up_at) }} 追平
          </span>
          <span v-else>归档未启用，启用后才会计算预计追平时间</span>
          <el-tooltip :content="overview.archive_progress.estimate_note"><span class="estimate-help">估算说明</span></el-tooltip>
        </div>
        <el-table :data="overview.archive_progress.tables" border size="small" max-height="480" class="progress-table">
          <el-table-column prop="table" label="数据表" min-width="220" fixed />
          <el-table-column label="进度" min-width="180">
            <template #default="{ row }"><el-progress :percentage="row.progress_percent" :status="row.caught_up ? 'success' : undefined" /></template>
          </el-table-column>
          <el-table-column label="已同步" min-width="120" align="right"><template #default="{ row }">{{ row.synced_rows.toLocaleString() }}</template></el-table-column>
          <el-table-column label="待同步" min-width="120" align="right"><template #default="{ row }">{{ row.pending_rows.toLocaleString() }}</template></el-table-column>
          <el-table-column label="源表记录" min-width="120" align="right"><template #default="{ row }">{{ row.source_rows.toLocaleString() }}</template></el-table-column>
          <el-table-column label="文件量" min-width="110" align="right"><template #default="{ row }">{{ formatBytes(row.archive_bytes) }}</template></el-table-column>
          <el-table-column label="游标更新时间" min-width="180"><template #default="{ row }">{{ formatTime(row.cursor_updated_at) }}</template></el-table-column>
        </el-table>
      </div>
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
import { getDataStorageOverview, isDataStorageOverview, runDataArchiveNow, updateDataArchiveConfig, type DataStorageOverview } from '../api/dataStorage'

const overview = ref<DataStorageOverview>(); const loading = ref(false); const saving = ref(false); const running = ref(false); const loadError = ref('')
const configLoaded = ref(false)
const form = reactive({ enabled: false, path: '/var/lib/ops-platform/data-archive', interval_seconds: 3600, batch_size: 2000, max_rows_per_run: 50000 })
async function load() {
  loading.value = true
  loadError.value = ''
  configLoaded.value = false
  try {
    const response: unknown = await getDataStorageOverview()
    if (!isDataStorageOverview(response)) throw new Error('invalid data storage overview')
    overview.value = response
    Object.assign(form, overview.value.archive)
    configLoaded.value = true
  } catch {
    overview.value = undefined
    loadError.value = '无法确认归档配置状态；为避免误显示为关闭或覆盖现有设置，配置操作已禁用。'
  } finally { loading.value = false }
}
async function save() { saving.value = true; try { await updateDataArchiveConfig(form); ElMessage.success('配置已保存'); await load() } catch { ElMessage.error('保存失败') } finally { saving.value = false } }
async function runNow() { running.value = true; try { const result = await runDataArchiveNow(); ElMessage.success(result.message || '同步完成'); await load() } catch { ElMessage.error('同步失败') } finally { running.value = false } }
function formatBytes(value: number) { if (!value) return '0 B'; const units = ['B','KB','MB','GB','TB']; const index = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1); return `${(value / 1024 ** index).toFixed(index ? 2 : 0)} ${units[index]}` }
function formatTime(value?: string) { return value ? new Date(value).toLocaleString() : '-' }
onMounted(load)
</script>

<style scoped>
.summary-grid{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:16px}.section-card{margin-top:16px}.archive-form{max-width:760px}.hint{margin-left:8px;color:var(--el-text-color-secondary)}.archive-progress{margin-top:24px}.progress-summary{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:16px;margin-bottom:18px}.estimate-line{display:flex;align-items:center;gap:14px;margin:12px 0;color:var(--el-text-color-regular)}.estimate-help{color:var(--el-color-primary);cursor:help}.progress-table{margin-top:12px}@media(max-width:900px){.summary-grid,.progress-summary{grid-template-columns:1fr}}
</style>
