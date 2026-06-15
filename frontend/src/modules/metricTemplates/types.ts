export interface TemplateConfigItem {
  key: string
  variable_key?: string
  title: string
  type: string
  unit: string
  query: string
  node_query?: string
  ttl_seconds?: number
  description?: string
}

export interface TemplateBlockDraft {
  key: string
  variable_key: string
  title: string
  type: string
  display_type: string
  unit: string
  query: string
  node_query: string
  ttl_seconds?: number
  cache_enabled?: boolean
  cache_mode?: 'prefer_cache' | 'cache_first'
  cache_ttl_seconds?: number
  stale_ttl_seconds?: number
  row_key_text: string
  queries_text: string
  columns_text: string
  description: string
}
