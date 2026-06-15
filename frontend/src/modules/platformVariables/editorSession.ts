import type {
  PlatformVariableItem,
  PlatformVariablePayload,
} from '../../api/platformVariables'
import {
  defaultForm,
  lifecycleFromVariable,
} from './lifecycle'
import type { VariableLifecycleForm } from './types'

export function createEditorFormState() {
  const form = defaultForm()
  return {
    form,
    lifecycle: lifecycleFromVariable(form),
  }
}

export function editEditorFormState(item: PlatformVariableItem) {
  const form: PlatformVariablePayload = {
    ...item,
    data_source_key: item.data_source?.definition_key || item.data_source_key || undefined,
    metric_template_key: item.metric_template?.definition_key || item.metric_template_key || undefined,
  }
  return {
    form,
    lifecycle: lifecycleFromVariable(form),
  }
}

export function assignEditorFormState(
  targetForm: PlatformVariablePayload,
  targetLifecycle: VariableLifecycleForm,
  state: { form: PlatformVariablePayload; lifecycle: VariableLifecycleForm },
) {
  Object.assign(targetForm, state.form)
  Object.assign(targetLifecycle, state.lifecycle)
}
