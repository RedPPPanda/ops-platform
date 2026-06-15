<template>
  <el-tabs v-model="activeLifecycleTab" class="lifecycle-editor advanced-tabs">
    <el-tab-pane label="调用" name="call">
      <div class="form-grid">
        <el-form-item label="默认展示">
          <el-switch v-model="lifecycle.displayEnabled" @change="syncLifecycleToForm" />
        </el-form-item>
        <el-form-item label="展示顺序">
          <el-input-number v-model="lifecycle.displayOrder" :min="0" controls-position="right" @change="syncLifecycleToForm" />
        </el-form-item>
        <el-form-item label="格式化">
          <el-select v-model="lifecycle.formatter" clearable filterable allow-create @change="syncLifecycleToForm">
            <el-option label="文本" value="" />
            <el-option v-for="item in formatterOptions" :key="item.value" :label="item.label" :value="item.value" />
          </el-select>
        </el-form-item>
        <el-form-item label="可调用">
          <el-switch v-model="lifecycle.availabilityCallable" @change="syncLifecycleToForm" />
        </el-form-item>
        <el-form-item label="调用范围">
          <el-select v-model="lifecycle.availabilityScope" @change="syncLifecycleToForm">
            <el-option v-for="item in availabilityScopeOptions" :key="item.value" :label="item.label" :value="item.value" />
          </el-select>
        </el-form-item>
        <el-form-item label="可用上下文">
          <el-select v-model="lifecycle.availabilityContexts" multiple filterable allow-create @change="syncLifecycleToForm">
            <el-option v-for="item in availabilityContextOptions" :key="item.value" :label="item.label" :value="item.value" />
          </el-select>
        </el-form-item>
        <el-form-item label="可见性">
          <el-select v-model="lifecycle.availabilityVisibility" @change="syncLifecycleToForm">
            <el-option v-for="item in availabilityVisibilityOptions" :key="item.value" :label="item.label" :value="item.value" />
          </el-select>
        </el-form-item>
      </div>
      <el-form-item label="悬浮提示">
        <el-input v-model="lifecycle.tooltipTemplate" placeholder="{{value}}" @input="syncLifecycleToForm" />
      </el-form-item>
    </el-tab-pane>

    <el-tab-pane label="策略" name="policy">
      <div class="policy-panel">
        <div class="policy-title">采样与缓存策略</div>
        <div class="policy-text">
          后台采样任务按刷新间隔生成变量样本，查询页面优先读取已缓存样本；缓存策略只描述变量数据如何保鲜和保留，不改变变量的业务语义。
        </div>
      </div>
      <div class="form-grid">
        <el-form-item label="后台采样">
          <el-switch v-model="lifecycle.samplingEnabled" @change="syncLifecycleToForm" />
        </el-form-item>
        <el-form-item label="刷新间隔">
          <el-input-number v-model="form.refresh_seconds" :min="10" :max="86400" controls-position="right" @change="syncLifecycleToForm" />
        </el-form-item>
        <el-form-item label="样本保留">
          <el-input-number v-model="form.retention_seconds" :min="60" :max="2592000" controls-position="right" @change="syncLifecycleToForm" />
        </el-form-item>
        <el-form-item label="查询缓存">
          <el-switch v-model="lifecycle.cacheEnabled" @change="syncLifecycleToForm" />
        </el-form-item>
        <el-form-item label="缓存 TTL">
          <el-input-number v-model="lifecycle.cacheTTLSeconds" :min="0" :max="86400" controls-position="right" @change="syncLifecycleToForm" />
        </el-form-item>
        <el-form-item label="过期宽限">
          <el-input-number v-model="lifecycle.staleSeconds" :min="0" :max="86400" controls-position="right" @change="syncLifecycleToForm" />
        </el-form-item>
        <el-form-item label="预览上限">
          <el-input-number v-model="lifecycle.previewLimit" :min="1" :max="1000" controls-position="right" @change="syncLifecycleToForm" />
        </el-form-item>
        <el-form-item label="失败策略">
          <el-select v-model="lifecycle.onError" @change="syncLifecycleToForm">
            <el-option v-for="item in onErrorOptions" :key="item.value" :label="item.label" :value="item.value" />
          </el-select>
        </el-form-item>
      </div>
    </el-tab-pane>

    <el-tab-pane label="高级" name="advanced">
      <div class="form-grid">
        <el-form-item label="维护方式">
          <el-select v-model="form.managed_by">
            <el-option label="配置提供" value="config" />
            <el-option label="用户自定义" value="user" />
            <el-option label="系统保留" value="system" />
          </el-select>
        </el-form-item>
        <el-form-item label="可见性">
          <el-select v-model="form.visibility">
            <el-option label="普通" value="normal" />
            <el-option label="高级" value="advanced" />
            <el-option label="隐藏" value="hidden" />
          </el-select>
        </el-form-item>
        <el-form-item label="优先级">
          <el-input-number v-model="form.priority" :min="1" controls-position="right" />
        </el-form-item>
        <el-form-item label="数据源">
          <el-select v-model="form.data_source_key" clearable filterable>
            <el-option v-for="item in dataSources" :key="item.id" :label="item.name" :value="item.definition_key" />
          </el-select>
        </el-form-item>
        <el-form-item label="模板">
          <el-select v-model="form.metric_template_key" clearable filterable>
            <el-option v-for="item in templates" :key="item.id" :label="item.name" :value="item.definition_key || item.name" />
          </el-select>
        </el-form-item>
      </div>
      <el-form-item label="完整配置">
        <div class="advanced-config-note">
          这里是写入配置文件的完整 config JSON。结构化表单会同步到这里，也可以直接编辑 JSON 后保存。
        </div>
        <el-input v-model="configText" type="textarea" :rows="8" spellcheck="false" @blur="syncLifecycleFromAdvanced" />
      </el-form-item>
      <el-form-item label="维度 JSON">
        <el-input v-model="dimensionsText" type="textarea" :rows="4" spellcheck="false" />
      </el-form-item>
      <el-form-item label="保护提示">
        <el-input v-model="lockFieldsText" type="textarea" :rows="3" spellcheck="false" />
      </el-form-item>
    </el-tab-pane>
  </el-tabs>
</template>

<script setup lang="ts">
import type { DataSourceItem } from '../../api/datasources'
import type { MetricTemplateItem } from '../../api/metricTemplates'
import type {
  PlatformVariablePayload,
  PlatformVariableSchemaOption,
} from '../../api/platformVariables'
import type { VariableLifecycleForm } from '../../modules/platformVariables/types'

const activeLifecycleTab = defineModel<'source' | 'extract' | 'call' | 'policy' | 'advanced'>('activeLifecycleTab', { required: true })
const configText = defineModel<string>('configText', { required: true })
const dimensionsText = defineModel<string>('dimensionsText', { required: true })
const lockFieldsText = defineModel<string>('lockFieldsText', { required: true })

defineProps<{
  availabilityContextOptions: PlatformVariableSchemaOption[]
  availabilityScopeOptions: PlatformVariableSchemaOption[]
  availabilityVisibilityOptions: PlatformVariableSchemaOption[]
  dataSources: DataSourceItem[]
  form: PlatformVariablePayload
  formatterOptions: PlatformVariableSchemaOption[]
  lifecycle: VariableLifecycleForm
  onErrorOptions: PlatformVariableSchemaOption[]
  syncLifecycleFromAdvanced: () => void
  syncLifecycleToForm: () => void
  templates: MetricTemplateItem[]
}>()
</script>

<style scoped>
.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 16px;
}

.policy-panel {
  margin-bottom: 12px;
  padding: 12px 14px;
  border: 1px solid #e4e7ed;
  border-radius: 8px;
  background: #fafafa;
}

.policy-title {
  margin-bottom: 4px;
  font-weight: 600;
  color: #303133;
}

.policy-text {
  color: #606266;
  font-size: 13px;
  line-height: 1.5;
}

.advanced-config-note {
  width: 100%;
  margin-bottom: 8px;
  color: #606266;
  font-size: 12px;
}

@media (max-width: 760px) {
  .form-grid {
    grid-template-columns: 1fr;
  }
}
</style>
