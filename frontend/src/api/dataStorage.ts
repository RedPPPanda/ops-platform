import request from './request'

export interface DataArchiveConfig {
  id: number
  enabled: boolean
  path: string
  interval_seconds: number
  batch_size: number
  max_rows_per_run: number
  last_started_at?: string
  last_finished_at?: string
  last_status: string
  last_message: string
}

export interface DataStorageOverview {
  database_size_bytes?: number
  estimated_rows?: number
  observed_at: string
  archive: DataArchiveConfig
  archive_progress?: DataArchiveProgress
  archive_progress_error_code?: string
  archive_progress_error?: string
  diagnostics_error_code?: string
  diagnostics_error?: string
  tables?: Array<{ name: string; estimated_rows: number; size_bytes: number }>
}

export function isDataStorageOverview(value: unknown): value is DataStorageOverview {
  if (!value || typeof value !== 'object') return false
  const archive = (value as { archive?: unknown }).archive
  return Boolean(archive && typeof archive === 'object' && typeof (archive as { enabled?: unknown }).enabled === 'boolean')
}

export interface DataArchiveTableProgress {
  table: string
  source_rows: number
  synced_rows: number
  pending_rows: number
  exported_rows: number
  progress_percent: number
  archive_bytes: number
  caught_up: boolean
  cursor_at?: string
  cursor_id: number
  cursor_updated_at?: string
}

export interface DataArchiveProgress {
  source_rows: number
  synced_rows: number
  pending_rows: number
  progress_percent: number
  archive_bytes: number
  tables_total: number
  tables_caught_up: number
  estimated_runs: number
  estimated_catch_up_at?: string
  estimated_catch_up_seconds?: number
  estimate_note: string
  observed_at: string
  tables: DataArchiveTableProgress[]
}

export const getDataStorageOverview = (): Promise<DataStorageOverview> => request.get('/api/v1/system/data-storage')
export const updateDataArchiveConfig = (payload: Pick<DataArchiveConfig, 'enabled' | 'path' | 'interval_seconds' | 'batch_size' | 'max_rows_per_run'>): Promise<DataArchiveConfig> => request.put('/api/v1/system/data-storage/archive', payload)
export const runDataArchiveNow = (): Promise<{ message: string }> => request.post('/api/v1/system/data-storage/archive/run', {}, { timeout: 600000 })
