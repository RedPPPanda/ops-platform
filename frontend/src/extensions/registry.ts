import GenericConfigEditor from './GenericConfigEditor.vue'
import GPFSRuntimeDetails from './gpfs/GPFSRuntimeDetails.vue'
import OOMRuntimeDetails from './oom/OOMRuntimeDetails.vue'
import NodeRiskShadowDiagnostics from './oom/NodeRiskShadowDiagnostics.vue'
import type { Component } from 'vue'
import type { ExtensionContribution } from './types'
import type { ExtensionPlatformItem } from '../api/extensions'

// The frontend registry contains optional extension UI contributions. The
// platform shell always uses GenericConfigEditor for schema-backed forms;
// custom editors are opt-in and remain extension-owned. Runtime detail cards
// are also optional contributions and do not affect the common management
// surface.
const runtimeContributions: Record<string, Component> = {
  'gpfs-storage-quota': GPFSRuntimeDetails,
  'slurm-oom-risk': OOMRuntimeDetails,
}

const shadowContributions: Record<string, Component> = {
  'slurm-oom-risk': NodeRiskShadowDiagnostics,
}

const customConfigEditors: Record<string, Component> = {}

export function extensionContribution(item?: ExtensionPlatformItem | null): ExtensionContribution {
  if (!item) return { config: GenericConfigEditor }
  const customKey = item.config_editor || item.key
  const configurationMode = item.ui?.configuration || item.editor_mode
  const customEditor = configurationMode === 'custom' ? customConfigEditors[customKey] : undefined
  return { config: customEditor || GenericConfigEditor, runtime: runtimeContributions[item.key], shadow: shadowContributions[item.key] }
}
