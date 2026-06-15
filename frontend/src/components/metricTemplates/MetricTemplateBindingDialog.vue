<template>
  <el-dialog v-model="visible" :title="editingBinding ? '编辑绑定' : '新建绑定'" width="760px">
    <el-form label-width="100px" class="template-form">
      <div class="form-grid">
        <el-form-item label="模板">
          <el-select v-model="form.template_key" class="full-width" filterable>
            <el-option v-for="item in templates" :key="item.id" :label="`${item.name} / ${templateTypeLabel(item.type)}`" :value="item.definition_key || item.name" />
          </el-select>
        </el-form-item>
        <el-form-item label="范围">
          <el-select v-model="form.target_type" class="full-width">
            <el-option label="全局" value="global" />
            <el-option label="集群" value="cluster" />
            <el-option label="角色" value="role" />
            <el-option label="节点" value="node" />
            <el-option label="标签选择器" value="label" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="form.target_type === 'cluster' || form.target_type === 'label'" label="集群">
          <el-select v-model="form.cluster_code" class="full-width" clearable>
            <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.code" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="form.target_type === 'role'" label="角色">
          <el-input v-model="form.role" placeholder="例如 gnode / cnode / io" />
        </el-form-item>
        <el-form-item v-if="form.target_type === 'node'" label="节点">
          <el-select v-model="form.node_hostname" class="full-width" filterable remote clearable :remote-method="searchNodes" :loading="nodesLoading">
            <el-option v-for="node in nodes" :key="node.id" :label="`${node.cluster?.name || node.cluster_id} / ${node.hostname}`" :value="node.hostname" />
          </el-select>
        </el-form-item>
        <el-form-item label="优先级">
          <el-input-number v-model="form.priority" :min="1" :max="10000" controls-position="right" />
        </el-form-item>
        <el-form-item label="启用"><el-switch v-model="form.enabled" /></el-form-item>
      </div>
      <el-form-item v-if="form.target_type === 'label'" label="选择器">
        <el-input v-model="selectorText" type="textarea" :rows="5" placeholder='{"role":"gnode","gpu_vendor":"nvidia"}' />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="visible = false">取消</el-button>
      <el-button type="primary" :loading="saving" @click="saveBinding">保存</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import type {
  ClusterItem,
  NodeItem,
} from '../../api/assets'
import type {
  MetricTemplateBindingItem,
  MetricTemplateBindingPayload,
  MetricTemplateItem,
} from '../../api/metricTemplates'
import { templateTypeLabel } from '../../modules/metricTemplates/options'

const visible = defineModel<boolean>('visible', { required: true })
const selectorText = defineModel<string>('selectorText', { required: true })

defineProps<{
  clusters: ClusterItem[]
  editingBinding: MetricTemplateBindingItem | null
  form: MetricTemplateBindingPayload
  nodes: NodeItem[]
  nodesLoading: boolean
  saveBinding: () => void
  saving: boolean
  searchNodes: (keyword: string) => void | Promise<void>
  templates: MetricTemplateItem[]
}>()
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

@media (max-width: 760px) {
  .form-grid {
    grid-template-columns: 1fr;
  }
}
</style>
