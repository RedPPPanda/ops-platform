import GenericConfigEditor from './GenericConfigEditor.vue'
import GPFSRuntimeDetails from './gpfs/GPFSRuntimeDetails.vue'
import OOMRuntimeDetails from './oom/OOMRuntimeDetails.vue'
import type { Component } from 'vue'
import type { ExtensionContribution } from './types'
import type { ExtensionPlatformItem } from '../api/extensions'

// These are public extension instances. They only contribute passive runtime
// detail cards; the common platform still owns configuration, State, Shadow,
// and Notification surfaces. Missing runtime fields render as '-' rather than
// making an unconfigured optional provider fail the page.
const runtimeContributions: Record<string, Component> = {
  'gpfs-storage-quota': GPFSRuntimeDetails,
  'slurm-oom-risk': OOMRuntimeDetails,
}

export function extensionContribution(item?: ExtensionPlatformItem | null): ExtensionContribution {
  return { config: GenericConfigEditor as Component, runtime: item ? runtimeContributions[item.key] : undefined }
}
