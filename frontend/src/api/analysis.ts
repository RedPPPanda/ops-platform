import request from './request'

export interface AnalysisPanelConfig {
  key: string
  title: string
  description: string
  section?: 'overview' | 'operations' | 'users' | string
  visualization: 'bar' | 'pie' | 'line' | string
  dataset: string
  group_by: string
  metric: string
  metric_variable: string
  op: string
  unit: string
  limit: number
  filters?: Record<string, string>
  condition: string
  threshold: number
  min_samples: number
  min_elapsed_seconds: number
  min_sustained_seconds: number
  row_action?: {
    type: string
    path: string
    query?: Record<string, string>
  }
}

export interface AnalysisTemplate {
  key: string
  title: string
  description: string
  default_range: string
  panels: AnalysisPanelConfig[]
}

export interface AnalysisDataRow {
  label: string
  value: number | null
  fields?: Record<string, unknown>
}

export interface AnalysisPanelResult extends AnalysisPanelConfig {
  status: string
  message: string
  rows: AnalysisDataRow[]
  summary: {
    total: number
    count: number
  }
}

export interface AnalysisDashboard {
  template_key: string
  title: string
  description: string
  cluster_id: number
  range: string
  from: string
  to: string
  panels: AnalysisPanelResult[]
  cache_key: string
  cache_hit: boolean
  cached_at?: string
}

export interface AlertEffectDetailResponse<T = Record<string, unknown>> {
  items: T[]
  total: number
  page: number
  page_size: number
  from: string
  to: string
}

export async function getAnalysisTemplates(): Promise<{ items: AnalysisTemplate[]; total: number }> {
  return request.get('/api/v1/analysis/templates')
}

export async function getAnalysisDashboard(key: string, params: { cluster_id: number; range?: string; from?: string; to?: string }): Promise<AnalysisDashboard> {
  return request.get(`/api/v1/analysis/dashboards/${key}`, { params, timeout: 120000 })
}

export async function getAlertEffectDetails(kind: string, params: {
  cluster_id: number
  range?: string
  from?: string
  to?: string
  page: number
  page_size: number
  user?: string
}): Promise<AlertEffectDetailResponse> {
  return request.get(`/api/v1/analysis/alert-effect/${kind}`, { params })
}
