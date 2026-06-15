import type {
  PlatformVariableFieldSchema,
  PlatformVariableKindSchema,
  PlatformVariablePayload,
} from '../../api/platformVariables'
import type { VariableLifecycleForm } from './types'

interface ValidatePlatformVariableInput {
  blockingFields: PlatformVariableFieldSchema[]
  form: PlatformVariablePayload
  lifecycle: VariableLifecycleForm
  schema: PlatformVariableKindSchema | null
  schemaFieldFilled: (path: string) => boolean
}

export function validatePlatformVariableForSave({
  blockingFields,
  form,
  lifecycle,
  schema,
  schemaFieldFilled,
}: ValidatePlatformVariableInput) {
  validateBasicFields(form, lifecycle)
  validateBySchema({ blockingFields, lifecycle, schema, schemaFieldFilled })
}

function validateBasicFields(form: PlatformVariablePayload, lifecycle: VariableLifecycleForm) {
  if (!form.source_type.trim()) {
    throw new Error('请选择参数来源')
  }
  if (!form.scope_type.trim()) {
    throw new Error('请选择对象范围')
  }
  if (!lifecycle.parameterKind.trim()) {
    throw new Error('请选择参数类型')
  }
  if (!lifecycle.runtimeType.trim()) {
    throw new Error('请选择运行类型')
  }
  if (!lifecycle.parameterRole.trim()) {
    throw new Error('请选择参数角色')
  }
  if (!lifecycle.availabilityScope.trim()) {
    throw new Error('请选择调用范围')
  }
  if (lifecycle.availabilityCallable && lifecycle.availabilityContexts.length === 0) {
    throw new Error('请选择至少一个可用上下文')
  }
  if (!lifecycle.availabilityVisibility.trim()) {
    throw new Error('请选择可见性')
  }
}

function validateBySchema({
  blockingFields,
  lifecycle,
  schema,
  schemaFieldFilled,
}: Omit<ValidatePlatformVariableInput, 'form'>) {
  if (schema) {
    const missing = blockingFields.filter((field) => !schemaFieldFilled(field.key))
    if (missing.length > 0) {
      throw new Error(`请补充${missing[0].label}`)
    }
    if (schema.source_types?.length && !schema.source_types.includes(lifecycle.sourceType)) {
      throw new Error(`${schema.label}不支持当前参数来源`)
    }
    if (schema.runtime_types?.length && !schema.runtime_types.includes(lifecycle.runtimeType)) {
      throw new Error(`${schema.label}不支持当前运行类型`)
    }
    return
  }

  if (lifecycle.sourceType === 'promql' && !lifecycle.query.trim()) {
    throw new Error('请输入 PromQL')
  }
  if (lifecycle.sourceType === 'transform' && !lifecycle.inputsText.trim()) {
    throw new Error('请输入输入参数')
  }
}
