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
  database_size_bytes: number
  estimated_rows: number
  observed_at: string
  archive: DataArchiveConfig
  tables: Array<{ name: string; estimated_rows: number; size_bytes: number }>
}

export const getDataStorageOverview = (): Promise<DataStorageOverview> => request.get('/api/v1/system/data-storage')
export const updateDataArchiveConfig = (payload: Pick<DataArchiveConfig, 'enabled' | 'path' | 'interval_seconds' | 'batch_size' | 'max_rows_per_run'>): Promise<DataArchiveConfig> => request.put('/api/v1/system/data-storage/archive', payload)
export const runDataArchiveNow = (): Promise<{ message: string }> => request.post('/api/v1/system/data-storage/archive/run', {}, { timeout: 600000 })
