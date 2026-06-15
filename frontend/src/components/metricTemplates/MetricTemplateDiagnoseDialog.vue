<template>
  <el-dialog v-model="visible" title="模板查询诊断" width="880px">
    <el-form label-width="90px" class="template-form">
      <div class="form-grid">
        <el-form-item label="范围">
          <el-segmented v-model="form.scope" :options="diagnoseScopeOptions" @change="clearDiagnoseResult" />
        </el-form-item>
        <el-form-item label="集群">
          <el-select v-model="form.cluster_id" class="full-width" filterable @change="handleDiagnoseClusterChange">
            <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="form.scope === 'node'" label="节点">
          <el-select v-model="form.node_id" class="full-width" filterable remote :remote-method="searchNodes" :loading="nodesLoading" @change="clearDiagnoseResult">
            <el-option v-for="node in diagnoseNodes" :key="node.id" :label="`${node.cluster?.name || node.cluster_id} / ${node.hostname}`" :value="node.id" />
          </el-select>
        </el-form-item>
      </div>
      <el-form-item label="配置项">
        <div class="diagnose-target">
          <strong>{{ diagnosingItem?.title || diagnosingItem?.key || '-' }}</strong>
          <span>{{ diagnosingTemplate?.name || '-' }}</span>
        </div>
      </el-form-item>
    </el-form>
    <div v-if="diagnoseResult" class="diagnose-result">
      <div class="diagnose-summary">
        <el-tag :type="diagnoseStatusType(diagnoseResult.status)">{{ diagnoseStatusText(diagnoseResult.status) }}</el-tag>
        <span>样本数：{{ diagnoseResult.sample_count }}</span>
        <span>数据源：{{ diagnoseResult.data_source || '-' }}</span>
        <span>最近样本：{{ formatTime(diagnoseResult.latest_at) }}</span>
      </div>
      <el-alert v-if="diagnoseResult.message" :title="diagnoseResult.message" :type="diagnoseResult.status === 'error' ? 'error' : 'warning'" show-icon :closable="false" />
      <div class="preview-heading">渲染后的查询语句</div>
      <el-input :model-value="diagnoseResult.rendered_query" type="textarea" :rows="3" readonly />
      <div class="preview-heading">样本预览</div>
      <el-table :data="diagnoseResult.samples || []" size="small" border>
        <el-table-column label="指标标签" min-width="360">
          <template #default="{ row }">{{ JSON.stringify(row.metric || {}) }}</template>
        </el-table-column>
        <el-table-column label="值" width="140">
          <template #default="{ row }">{{ formatMetricValue(row.value) }}</template>
        </el-table-column>
        <el-table-column label="时间" width="190">
          <template #default="{ row }">{{ formatTime(row.observed_at) }}</template>
        </el-table-column>
      </el-table>
    </div>
    <template #footer>
      <el-button @click="visible = false">关闭</el-button>
      <el-button type="primary" :loading="diagnosing" @click="runDiagnose">执行测试</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import type {
  ClusterItem,
  NodeItem,
} from '../../api/assets'
import type {
  DiagnoseMetricTemplateResponse,
  MetricTemplateItem,
} from '../../api/metricTemplates'
import {
  diagnoseStatusText,
  diagnoseStatusType,
  formatMetricValue,
  formatTime,
} from '../../modules/metricTemplates/display'
import { diagnoseScopeOptions } from '../../modules/metricTemplates/options'
import type { TemplateConfigItem } from '../../modules/metricTemplates/types'

const visible = defineModel<boolean>('visible', { required: true })
const diagnoseResult = defineModel<DiagnoseMetricTemplateResponse | null>('diagnoseResult', { required: true })

defineProps<{
  clusters: ClusterItem[]
  diagnoseNodes: NodeItem[]
  diagnosing: boolean
  diagnosingItem: TemplateConfigItem | null
  diagnosingTemplate: MetricTemplateItem | null
  form: {
    scope: 'cluster' | 'node'
    cluster_id?: number
    node_id?: number
  }
  handleDiagnoseClusterChange: () => void
  nodesLoading: boolean
  runDiagnose: () => void
  searchNodes: (keyword: string) => void | Promise<void>
}>()

function clearDiagnoseResult() {
  diagnoseResult.value = null
}
</script>

<style scoped>
.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 14px;
}

.full-width {
  width: 100%;
}

.preview-heading {
  margin-top: 12px;
  margin-bottom: 8px;
  color: var(--ops-text-muted);
  font-size: 13px;
}

.diagnose-target,
.diagnose-summary {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}

.diagnose-target span,
.diagnose-summary {
  color: var(--ops-text-muted);
  font-size: 13px;
}

.diagnose-result {
  display: grid;
  gap: 12px;
}

@media (max-width: 760px) {
  .form-grid {
    grid-template-columns: 1fr;
  }
}
</style>
