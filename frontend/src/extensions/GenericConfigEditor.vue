<template>
  <div class="generic-editor">
    <el-alert
      v-if="!schemaFields.length"
      title="该扩展暂未提供可编辑配置 Schema"
      description="平台已发现该扩展，但它当前只提供通用查看能力。配置字段必须由扩展声明，平台不会自行猜测业务配置。"
      type="info"
      :closable="false"
      show-icon
    />
    <div v-if="!schemaFields.length" class="generic-config-grid">
      <div>
        <h3>当前配置</h3>
        <pre>{{ jsonText(props.current) }}</pre>
      </div>
      <div>
        <h3>默认配置</h3>
        <pre>{{ jsonText(props.defaults) }}</pre>
      </div>
    </div>

    <template v-else>
      <el-alert
        v-if="props.schema.description"
        :title="props.schema.description"
        type="info"
        :closable="false"
        show-icon
        class="schema-description"
      />

      <el-form label-position="top" class="config-form">
        <section v-for="group in fieldGroups" :key="group.name || 'default'" class="field-group">
          <h3 v-if="group.name">{{ group.name }}</h3>
          <div class="form-grid">
            <el-form-item v-for="field in group.fields" v-show="fieldVisible(field)" :key="field.key" :label="field.label">
              <el-switch
                v-if="field.type === 'boolean'"
                :model-value="Boolean(form[field.key])"
                :disabled="!props.canEdit || field.readonly"
                @update:model-value="setValue(field.key, $event)"
              />

              <el-select
                v-else-if="field.type === 'enum'"
                class="full-width"
                :model-value="form[field.key]"
                :disabled="!props.canEdit || field.readonly"
                @update:model-value="setValue(field.key, $event)"
              >
                <el-option v-for="option in field.options || []" :key="optionKey(option.value)" :label="option.label" :value="option.value" />
              </el-select>

              <el-input
                v-else-if="field.type === 'string'"
                :model-value="stringValue(field.key)"
                :disabled="!props.canEdit || field.readonly"
                :placeholder="field.placeholder"
                clearable
                @update:model-value="setValue(field.key, $event)"
              />

              <div v-else-if="field.type === 'duration'" class="duration-control">
                <el-input-number
                  :model-value="durationDraftFor(field.key).value"
                  :disabled="!props.canEdit || field.readonly"
                  :min="durationInputMin(field)"
                  :max="durationInputMax(field)"
                  controls-position="right"
                  @update:model-value="updateDurationValue(field.key, $event)"
                />
                <el-select
                  class="duration-unit"
                  :model-value="durationDraftFor(field.key).unit"
                  :disabled="!props.canEdit || field.readonly"
                  @update:model-value="updateDurationUnit(field.key, $event)"
                >
                  <el-option v-for="unit in durationUnits" :key="unit.value" :label="unit.label" :value="unit.value" />
                </el-select>
              </div>

              <div v-else class="number-control">
                <el-input-number
                  :model-value="numberValue(field.key)"
                  :disabled="!props.canEdit || field.readonly"
                  :min="field.min"
                  :max="field.max"
                  :precision="field.type === 'integer' ? 0 : 2"
                  controls-position="right"
                  @update:model-value="setNumberValue(field.key, $event)"
                />
                <span v-if="field.unit" class="input-suffix">{{ field.unit }}</span>
              </div>

              <div v-if="field.description" class="field-hint">{{ field.description }}</div>
              <div v-if="field.readonly" class="field-hint">只读字段</div>
              <div class="field-key">Runtime key: {{ field.key }}</div>
            </el-form-item>
          </div>
        </section>
      </el-form>

      <div class="editor-actions">
        <el-tag v-if="!props.canEdit" type="info">只读</el-tag>
        <el-button :disabled="!props.canEdit" @click="resetToDefaults">恢复默认值</el-button>
        <el-button type="primary" :loading="props.saving" :disabled="!props.canEdit" @click="submit">保存配置</el-button>
      </div>

      <div class="config-snapshot">
        <div class="section-heading compact-heading">
          <div>
            <h3>当前配置 / 默认配置</h3>
            <p>字段名称、说明和默认值来自当前扩展的 Config Schema；恢复默认后仍需点击“保存配置”才能调用后端接口。</p>
          </div>
        </div>
        <el-table :data="configRows" border size="small">
          <el-table-column prop="label" label="参数" min-width="190" />
          <el-table-column prop="key" label="Runtime key" min-width="220" show-overflow-tooltip />
          <el-table-column prop="current" label="当前生效值" min-width="180" />
          <el-table-column prop="default" label="默认值" min-width="180" />
        </el-table>
      </div>

      <div class="schema-preview">
        <h3>配置说明</h3>
        <p>该页面只编辑扩展已经声明并实现的配置 key。字段的业务含义由扩展 Runtime 负责，Schema 只负责类型、校验和展示元数据。</p>
        <p class="muted">每轮任务开始时读取一次配置快照；管理员在执行期间再次保存，不会改变当前正在运行的这一轮。</p>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { formatDurationSeconds } from '../utils/format'
import type { ExtensionConfig, ExtensionConfigField } from '../api/extensions'
import type { ExtensionEditorProps } from './types'

type DurationUnit = 'seconds' | 'minutes' | 'hours' | 'days'
interface DurationDraft { value: number; unit: DurationUnit }
interface ConfigRow { label: string; key: string; current: string; default: string }
interface FieldGroup { name: string; fields: ExtensionConfigField[] }

const props = defineProps<ExtensionEditorProps>()
const emit = defineEmits<{ (event: 'save', config: ExtensionConfig): void }>()

const durationUnits: Array<{ label: string; value: DurationUnit }> = [
  { label: '秒', value: 'seconds' },
  { label: '分钟', value: 'minutes' },
  { label: '小时', value: 'hours' },
  { label: '天', value: 'days' },
]
const durationFactors: Record<DurationUnit, number> = { seconds: 1, minutes: 60, hours: 3600, days: 86400 }
const form = reactive<Record<string, unknown>>({})
const durationDrafts = reactive<Record<string, DurationDraft>>({})

const schemaFields = computed(() => [...(props.schema?.fields || [])].sort((left, right) => (left.order || 0) - (right.order || 0)))
const fieldGroups = computed<FieldGroup[]>(() => {
  const groups = new Map<string, ExtensionConfigField[]>()
  for (const field of schemaFields.value) {
    const group = field.group || ''
    const fields = groups.get(group) || []
    fields.push(field)
    groups.set(group, fields)
  }
  return Array.from(groups.entries()).map(([name, fields]) => ({ name, fields }))
})
const configRows = computed<ConfigRow[]>(() => schemaFields.value.map((field) => ({
  label: field.label,
  key: field.key,
  current: formatFieldValue(field, toConfig()[field.key]),
  default: formatFieldValue(field, props.defaults[field.key] ?? field.default),
})))

watch(() => [props.current, props.schema], () => applyConfig(props.current), { immediate: true, deep: true })

function applyConfig(config: ExtensionConfig) {
  for (const key of Object.keys(form)) delete form[key]
  for (const key of Object.keys(durationDrafts)) delete durationDrafts[key]
  for (const field of schemaFields.value) {
    const value = config?.[field.key] === undefined ? field.default : config[field.key]
    form[field.key] = normalizeValue(field, value)
    if (field.type === 'duration') setDuration(field.key, asNumber(value, 0))
  }
}

function normalizeValue(field: ExtensionConfigField, value: unknown): unknown {
  if (field.type === 'boolean') return typeof value === 'boolean' ? value : Boolean(field.default)
  if (field.type === 'string') return value == null ? '' : String(value)
  if (['number', 'integer', 'percentage', 'duration'].includes(field.type)) return asNumber(value, asNumber(field.default, 0))
  return value
}

function fieldVisible(field: ExtensionConfigField) {
  const condition = field.visible_when
  if (!condition) return true
  const value = form[condition.key]
  switch (condition.operator) {
    case 'exists': return value !== undefined && value !== null
    case 'not_exists': return value === undefined || value === null
    case '==': return valuesEqual(value, condition.value)
    case '!=': return !valuesEqual(value, condition.value)
    default: return false
  }
}

function valuesEqual(left: unknown, right: unknown) {
  if (typeof left === 'number' && typeof right === 'number') return left === right
  return String(left ?? '') === String(right ?? '')
}

function setValue(key: string, value: unknown) { form[key] = value }
function stringValue(key: string) { return typeof form[key] === 'string' ? form[key] as string : form[key] == null ? '' : String(form[key]) }
function numberValue(key: string) { return typeof form[key] === 'number' && Number.isFinite(form[key]) ? form[key] as number : undefined }
function setNumberValue(key: string, value: number | undefined) { form[key] = value == null ? undefined : value }
function optionKey(value: unknown) { return `${typeof value}:${String(value)}` }

function durationDraftFor(key: string): DurationDraft {
  if (!durationDrafts[key]) durationDrafts[key] = { value: 0, unit: 'seconds' }
  return durationDrafts[key]
}

function setDuration(key: string, seconds: number) {
  const value = Math.max(0, Math.round(seconds || 0))
  const candidates: Array<[DurationUnit, number]> = [['days', 86400], ['hours', 3600], ['minutes', 60], ['seconds', 1]]
  const selected = candidates.find(([, factor]) => value > 0 && value % factor === 0) || ['seconds', 1] as [DurationUnit, number]
  durationDrafts[key] = { unit: selected[0], value: value === 0 ? 0 : Math.max(1, value / selected[1]) }
}

function updateDurationValue(key: string, value: number | undefined) {
  durationDraftFor(key).value = value == null ? 0 : value
}

function updateDurationUnit(key: string, unit: DurationUnit) {
  durationDraftFor(key).unit = unit
}

function durationSeconds(key: string) {
  const draft = durationDraftFor(key)
  return Math.max(0, Math.round((draft.value || 0) * durationFactors[draft.unit]))
}

function durationInputMin(field: ExtensionConfigField) {
  if (field.min == null) return undefined
  return Math.ceil(field.min / durationFactors[durationDraftFor(field.key).unit])
}

function durationInputMax(field: ExtensionConfigField) {
  if (field.max == null) return undefined
  return Math.floor(field.max / durationFactors[durationDraftFor(field.key).unit])
}

function toConfig(): ExtensionConfig {
  const config: ExtensionConfig = {}
  for (const field of schemaFields.value) config[field.key] = field.type === 'duration' ? durationSeconds(field.key) : form[field.key]
  return config
}

function submit() {
  if (!props.canEdit) return
  const error = validateConfig()
  if (error) {
    ElMessage.error(error)
    return
  }
  emit('save', toConfig())
}

function validateConfig() {
  const config = toConfig()
  for (const field of schemaFields.value) {
    if (!fieldVisible(field)) continue
    const value = config[field.key]
    if (field.required && isEmpty(value)) return `${field.label}为必填项`
    if (value == null) continue
    if (['number', 'integer', 'percentage', 'duration'].includes(field.type)) {
      if (typeof value !== 'number' || !Number.isFinite(value)) return `${field.label}必须是有效数字`
      if ((field.type === 'integer' || field.type === 'duration') && !Number.isInteger(value)) return `${field.label}必须是整数`
      if (field.min != null && value < field.min) return `${field.label}不能小于 ${field.min}`
      if (field.max != null && value > field.max) return `${field.label}不能大于 ${field.max}`
    }
    if (field.type === 'enum' && !(field.options || []).some((option) => valuesEqual(option.value, value))) return `${field.label}的取值无效`
  }
  return ''
}

function isEmpty(value: unknown) { return value == null || (typeof value === 'string' && !value.trim()) }

function formatFieldValue(field: ExtensionConfigField, value: unknown) {
  if (value == null || value === '') return '-'
  if (field.type === 'boolean') return value ? '是' : '否'
  if (field.type === 'duration') return formatDurationSeconds(asNumber(value, 0))
  if (field.type === 'percentage') return `${asNumber(value, 0)}${field.unit || '%'}`
  if (field.type === 'enum') return (field.options || []).find((option) => valuesEqual(option.value, value))?.label || String(value)
  return String(value)
}

function asNumber(value: unknown, fallback: number) {
  const numeric = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(numeric) ? numeric : fallback
}

function resetToDefaults() {
  applyConfig(props.defaults)
  ElMessage.info('已加载默认值，请点击“保存配置”完成恢复')
}

function jsonText(value: unknown) {
  try {
    return JSON.stringify(value || {}, null, 2)
  } catch {
    return String(value)
  }
}
</script>

<style scoped>
.generic-editor { max-width: 1100px; }
.schema-description { margin-bottom: 18px; }
.generic-config-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 18px; margin-top: 20px; }
.generic-config-grid h3 { margin: 0 0 8px; color: var(--ops-text); }
.generic-config-grid pre { overflow: auto; min-height: 120px; margin: 0; padding: 14px; border-radius: var(--ops-radius); background: var(--ops-surface-muted); color: var(--ops-text); font-size: 12px; line-height: 1.5; }
.field-group + .field-group { margin-top: 8px; padding-top: 18px; border-top: 1px solid var(--ops-border); }
.field-group h3 { margin: 0 0 12px; color: var(--ops-text); font-size: 15px; }
.form-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 2px 24px; }
.field-hint { margin-top: 5px; color: var(--ops-text-muted); font-size: 12px; line-height: 1.4; }
.field-key { margin-top: 4px; color: var(--ops-text-muted); font-size: 11px; line-height: 1.3; }
.duration-control, .number-control { display: flex; gap: 8px; width: 100%; }
.duration-control :deep(.el-input-number), .number-control :deep(.el-input-number) { flex: 1; min-width: 0; }
.duration-unit { width: 92px; flex: 0 0 92px; }
.full-width { width: 100%; }
.input-suffix { display: inline-flex; align-items: center; height: 32px; margin-left: 2px; color: var(--ops-text-muted); }
.editor-actions { display: flex; justify-content: flex-end; gap: 10px; margin-top: 8px; }
.config-snapshot, .schema-preview { margin-top: 24px; padding-top: 20px; border-top: 1px solid var(--ops-border); }
.section-heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 18px; margin-bottom: 18px; }
.compact-heading { margin-bottom: 12px; }
.section-heading h3, .schema-preview h3 { margin: 0; color: var(--ops-text); }
.section-heading p, .schema-preview p { margin: 6px 0 0; color: var(--ops-text-muted); line-height: 1.6; }
.muted { color: var(--ops-text-muted); }
@media (max-width: 720px) { .form-grid, .generic-config-grid { grid-template-columns: 1fr; } .editor-actions { justify-content: flex-start; flex-wrap: wrap; } }
</style>

