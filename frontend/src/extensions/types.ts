import type { Component } from 'vue'
import type { ExtensionConfig, ExtensionConfigSchema, ExtensionPlatformItem, ExtensionRuntimeStatus } from '../api/extensions'

export interface ExtensionEditorProps {
  extension: ExtensionPlatformItem
  current: ExtensionConfig
  defaults: ExtensionConfig
  schema: ExtensionConfigSchema
  canEdit: boolean
  saving?: boolean
}

export interface ExtensionRuntimeProps {
  extension: ExtensionPlatformItem
  config: ExtensionConfig
  runtime: ExtensionRuntimeStatus
}

export interface ExtensionContribution {
  config: Component
  runtime?: Component
  shadow?: Component
}

