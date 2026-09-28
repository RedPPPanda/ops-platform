import GenericConfigEditor from './GenericConfigEditor.vue'
import type { Component } from 'vue'
import type { ExtensionContribution } from './types'
import type { ExtensionPlatformItem } from '../api/extensions'

// Public builds provide the common editor/runtime shell. Domain-specific
// Provider-specific extension contributions are intentionally not registered
// by the empty public registry.
export function extensionContribution(_item?: ExtensionPlatformItem | null): ExtensionContribution {
  return { config: GenericConfigEditor as Component }
}
