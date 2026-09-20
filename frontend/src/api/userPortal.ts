import request from './request'

export interface UserStorageQuotaItem {
  cluster_id: number
  cluster_name: string
  cluster_code: string
  filesystem: string
  fileset: string
  quota_scope?: string | null
  object_name: string
  object_id: string
  block_usage_bytes?: number | null
  block_quota_bytes?: number | null
  block_limit_bytes?: number | null
  block_usage_ratio?: number | null
  files_usage?: number | null
  files_quota?: number | null
  files_limit?: number | null
  files_usage_ratio?: number | null
  observed_at?: string | null
}

export async function getMyStorageQuotas(params?: { cluster_id?: number }): Promise<{
  items: UserStorageQuotaItem[]
  total: number
  status: string
  message: string
}> {
  return request.get('/api/v1/user/storage/quotas', { params })
}
