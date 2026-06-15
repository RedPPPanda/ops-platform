<template>
  <div class="task-section">
    <div class="task-section-title">Source</div>
    <div class="form-grid">
      <el-form-item>
        <template #label>
          <span class="label-with-tip">
            数据源范围
            <el-tooltip content="决定这个任务读取哪些 Prometheus 数据源。选全部表示对当前可见的数据源都生效；选指定时只对勾选的数据源生效。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-radio-group v-model="scope.source">
          <el-radio-button label="all">全部</el-radio-button>
          <el-radio-button label="selected">指定</el-radio-button>
        </el-radio-group>
      </el-form-item>
      <el-form-item v-if="scope.source === 'selected'">
        <template #label>
          <span class="label-with-tip">
            数据源
            <el-tooltip content="真正参与执行的 Prometheus 数据源列表。这里为空时，任务不会自动补默认数据源。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-select v-model="draft.source.data_source_keys" multiple filterable class="full-width" placeholder="至少选择一个 Prometheus 数据源">
          <el-option v-for="item in dataSources" :key="item.id" :label="item.name" :value="item.definition_key" />
        </el-select>
      </el-form-item>
      <el-form-item>
        <template #label>
          <span class="label-with-tip">
            集群范围
            <el-tooltip content="决定这个任务在哪些集群上执行。选全部时由后端按当前数据源绑定的集群范围处理；选指定时只覆盖勾选的集群。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-radio-group v-model="scope.cluster">
          <el-radio-button label="all">全部</el-radio-button>
          <el-radio-button label="selected">指定</el-radio-button>
        </el-radio-group>
      </el-form-item>
      <el-form-item v-if="scope.cluster === 'selected'">
        <template #label>
          <span class="label-with-tip">
            集群
            <el-tooltip content="任务实际执行和写入结果所覆盖的集群列表。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-select v-model="draft.source.cluster_codes" multiple filterable class="full-width" placeholder="选择集群">
          <el-option v-for="item in clusters" :key="item.id" :label="clusterOptionLabel(item)" :value="item.code" />
        </el-select>
      </el-form-item>
    </div>
  </div>
</template>

<script setup lang="ts">
import { QuestionFilled } from '@element-plus/icons-vue'
import type { ClusterItem } from '../../api/assets'
import type { DataSourceItem } from '../../api/datasources'
import type { TaskDraft, TaskScope } from './taskTypes'

defineProps<{
  draft: TaskDraft
  scope: TaskScope
  dataSources: DataSourceItem[]
  clusters: ClusterItem[]
}>()

function clusterOptionLabel(item: ClusterItem) {
  const prefix = item.code || item.name || `#${item.id}`
  const suffix = item.name && item.name !== item.code ? ` · ${item.name}` : ''
  return `${prefix}${suffix}`
}
</script>
