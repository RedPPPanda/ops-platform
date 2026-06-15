<template>
  <el-dialog v-model="visible" :title="editingTemplate ? '编辑模板' : '新建模板'" width="1080px">
    <el-form label-width="100px" class="template-form">
      <div class="form-grid">
        <el-form-item label="名称"><el-input v-model="form.name" /></el-form-item>
        <el-form-item label="类型">
          <el-select v-model="form.type" class="full-width" @change="handleTemplateTypeChange">
            <el-option v-for="item in templateTypeOptions" :key="item.value" :label="item.label" :value="item.value" />
          </el-select>
        </el-form-item>
        <el-form-item label="启用"><el-switch v-model="form.enabled" /></el-form-item>
      </div>
      <el-form-item label="说明"><el-input v-model="form.description" /></el-form-item>
      <el-form-item v-if="usesBlockEditor" label="面板标题"><el-input v-model="templateConfigTitle" @input="syncVisualConfigToText" /></el-form-item>
      <el-tabs v-if="usesBlockEditor" v-model="templateEditorMode" class="config-editor-tabs">
        <el-tab-pane label="展示块" name="visual">
          <div class="blocks-editor">
            <div class="blocks-toolbar">
              <el-button size="small" type="primary" @click="addTemplateBlock('line_chart')">新增折线图</el-button>
              <el-button size="small" @click="addTemplateBlock('table')">新增表格</el-button>
            </div>
            <el-table :data="templateBlocks" size="small" border>
              <el-table-column type="index" width="48" />
              <el-table-column prop="key" label="Key" width="150">
                <template #default="{ row }"><el-input v-model="row.key" size="small" @input="syncVisualConfigToText" /></template>
              </el-table-column>
              <el-table-column label="平台变量" width="260">
                <template #default="{ row }">
                  <el-select v-model="row.variable_key" size="small" filterable clearable class="full-width" @change="applyBlockVariable(row)">
                    <el-option v-for="item in blockVariableOptions" :key="item.key" :label="`${item.name}（${item.key}）`" :value="item.key" />
                  </el-select>
                </template>
              </el-table-column>
              <el-table-column prop="title" label="名称" width="160">
                <template #default="{ row }"><el-input v-model="row.title" size="small" @input="syncVisualConfigToText" /></template>
              </el-table-column>
              <el-table-column label="模式" width="120">
                <template #default="{ row }">
                  <el-select v-model="row.display_type" size="small" @change="handleBlockDisplayTypeChange(row)">
                    <el-option label="折线图" value="line_chart" />
                    <el-option label="表格" value="table" />
                    <el-option label="状态值" value="stat" />
                    <el-option label="状态" value="status" />
                  </el-select>
                </template>
              </el-table-column>
              <el-table-column prop="unit" label="单位" width="90">
                <template #default="{ row }"><el-input v-model="row.unit" size="small" @input="syncVisualConfigToText" /></template>
              </el-table-column>
              <el-table-column label="缓存" width="220">
                <template #default="{ row }">
                  <div class="cache-editor">
                    <el-switch v-model="row.cache_enabled" size="small" @change="syncVisualConfigToText" />
                    <el-select v-model="row.cache_mode" size="small" clearable placeholder="默认" @change="syncVisualConfigToText">
                      <el-option label="优先缓存" value="prefer_cache" />
                      <el-option label="缓存优先" value="cache_first" />
                    </el-select>
                    <el-input-number v-model="row.cache_ttl_seconds" size="small" :min="0" :controls="false" placeholder="新鲜期" @change="syncVisualConfigToText" />
                    <el-input-number v-model="row.stale_ttl_seconds" size="small" :min="0" :controls="false" placeholder="保留期" @change="syncVisualConfigToText" />
                  </div>
                </template>
              </el-table-column>
              <el-table-column label="查询语句 / 查询配置" min-width="320">
                <template #default="{ row }">
                  <el-input
                    v-if="row.display_type !== 'table'"
                    v-model="row.query"
                    size="small"
                    type="textarea"
                    :rows="2"
                    :disabled="Boolean(row.variable_key)"
                    @input="syncVisualConfigToText"
                  />
                  <el-input
                    v-else
                    v-model="row.queries_text"
                    size="small"
                    type="textarea"
                    :rows="3"
                    placeholder='{"value":"metric{site=\"$cluster\"}"}'
                    @input="syncVisualConfigToText"
                  />
                </template>
              </el-table-column>
              <el-table-column label="节点查询 / 表格列" min-width="280">
                <template #default="{ row }">
                  <el-input
                    v-if="row.display_type !== 'table'"
                    v-model="row.node_query"
                    size="small"
                    type="textarea"
                    :rows="2"
                    :disabled="Boolean(row.variable_key)"
                    @input="syncVisualConfigToText"
                  />
                  <el-input
                    v-else
                    v-model="row.columns_text"
                    size="small"
                    type="textarea"
                    :rows="3"
                    placeholder='[{"key":"name","title":"名称","source":"label","label":"name"}]'
                    @input="syncVisualConfigToText"
                  />
                </template>
              </el-table-column>
              <el-table-column label="操作" width="76" fixed="right">
                <template #default="{ $index }">
                  <el-button size="small" type="danger" @click="removeTemplateBlock($index)">删除</el-button>
                </template>
              </el-table-column>
            </el-table>
          </div>
        </el-tab-pane>
        <el-tab-pane label="JSON" name="json">
          <el-input v-model="templateConfigText" type="textarea" :rows="16" :placeholder="templatePlaceholder" @change="syncTextToVisualConfig" />
        </el-tab-pane>
      </el-tabs>
      <el-form-item v-else label="模板配置">
        <el-input v-model="templateConfigText" type="textarea" :rows="14" :placeholder="templatePlaceholder" />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="visible = false">取消</el-button>
      <el-button type="primary" :loading="saving" @click="saveTemplate">保存</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import type { PlatformVariableItem } from '../../api/platformVariables'
import type {
  MetricTemplateItem,
  MetricTemplatePayload,
} from '../../api/metricTemplates'
import type { TemplateBlockDraft } from '../../modules/metricTemplates/types'

interface SelectOption {
  label: string
  value: string
}

const visible = defineModel<boolean>('visible', { required: true })
const templateConfigText = defineModel<string>('templateConfigText', { required: true })
const templateConfigTitle = defineModel<string>('templateConfigTitle', { required: true })
const templateEditorMode = defineModel<'visual' | 'json'>('templateEditorMode', { required: true })
const templateBlocks = defineModel<TemplateBlockDraft[]>('templateBlocks', { required: true })

defineProps<{
  addTemplateBlock: (type: 'line_chart' | 'table') => void
  applyBlockVariable: (row: TemplateBlockDraft) => void
  blockVariableOptions: PlatformVariableItem[]
  editingTemplate: MetricTemplateItem | null
  form: MetricTemplatePayload
  handleBlockDisplayTypeChange: (row: TemplateBlockDraft) => void
  handleTemplateTypeChange: (type: string) => void
  removeTemplateBlock: (index: number) => void
  saveTemplate: () => void
  saving: boolean
  syncTextToVisualConfig: () => boolean
  syncVisualConfigToText: () => void
  templatePlaceholder: string
  templateTypeOptions: SelectOption[]
  usesBlockEditor: boolean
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

.config-editor-tabs {
  margin-left: 100px;
}

.blocks-editor {
  display: grid;
  gap: 10px;
}

.blocks-toolbar {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
}

.cache-editor {
  display: grid;
  grid-template-columns: 46px minmax(0, 1fr);
  gap: 6px;
  align-items: center;
}

.cache-editor :deep(.el-input-number) {
  width: 100%;
}

@media (max-width: 760px) {
  .form-grid {
    grid-template-columns: 1fr;
  }

  .config-editor-tabs {
    margin-left: 0;
  }
}
</style>
