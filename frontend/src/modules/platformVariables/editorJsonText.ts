import type { PlatformVariablePayload } from '../../api/platformVariables'

export function parseJSONText(text: string, label: string) {
  try {
    return JSON.parse(text || '{}')
  } catch {
    throw new Error(`${label} 格式错误`)
  }
}

export function formTextSnapshot(form: PlatformVariablePayload) {
  return {
    configText: JSON.stringify(form.config || {}, null, 2),
    dimensionsText: JSON.stringify(form.dimensions || {}, null, 2),
    lockFieldsText: JSON.stringify(form.lock_fields || {}, null, 2),
  }
}
