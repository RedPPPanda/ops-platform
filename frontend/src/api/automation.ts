import request from './request'

export interface AutomationConfigField {
  key: string
  title: string
  type: string
  required: boolean
  default?: unknown
  options?: string[]
  description?: string
}

export interface AutomationNodeType {
  type: string
  title: string
  category: string
  description: string
  inputs: string[]
  outputs: string[]
  output_schema: AutomationOutputField[]
  routes: string[]
  config_schema: AutomationConfigField[]
  trigger: boolean
  waitable: boolean
  dynamic_outputs?: boolean
}

export interface AutomationOutputField {
  path: string
  label: string
  type: string
  example?: unknown
  description?: string
  sensitive?: boolean
  optional?: boolean
}

export interface AutomationNode {
  id: string
  type: string
  name: string
  position?: { x: number; y: number }
  config: Record<string, unknown>
  retry?: { max_attempts?: number; backoff_seconds?: number }
}

export interface AutomationEdge {
  id: string
  from: string
  to: string
  route?: string
  condition?: string
}

export interface AutomationDefinition {
  schema_version: number
  nodes: AutomationNode[]
  edges: AutomationEdge[]
}

export interface AutomationWorkflow {
  id: number
  key: string
  name: string
  category: string
  description: string
  enabled: boolean
  archived: boolean
  published_version: number
  created_by: string
  updated_by: string
  created_at: string
  updated_at: string
}

export interface AutomationVersion {
  id: number
  workflow_id: number
  version: number
  status: string
  definition: AutomationDefinition
  checksum: string
  created_by: string
  published_by: string
  published_at?: string
  created_at: string
  updated_at: string
}

export interface AutomationWorkflowDetail {
  workflow: AutomationWorkflow
  draft?: AutomationVersion
  published?: AutomationVersion
}

export interface AutomationValidationIssue {
  path: string
  code: string
  message: string
}

export interface AutomationValidation {
  valid: boolean
  issues: AutomationValidationIssue[]
}

export interface AutomationRun {
  id: number
  workflow_id: number
  workflow_version_id: number
  status: string
  trigger_type: string
  idempotency_key: string
  current_node_id: string
  input: Record<string, unknown>
  context: Record<string, unknown>
  output: Record<string, unknown>
  error: string
  started_at?: string
  waiting_until?: string
  finished_at?: string
  created_at: string
  updated_at: string
}

export interface AutomationStepRun {
  id: number
  workflow_run_id: number
  node_id: string
  node_type: string
  status: string
  attempt: number
  input: Record<string, unknown>
  output: Record<string, unknown>
  error: string
  started_at?: string
  waiting_until?: string
  finished_at?: string
}

export async function getAutomationNodeTypes(): Promise<{ items: AutomationNodeType[]; schema_version: number }> {
  return request.get('/api/v1/automation/node-types')
}

export async function getAutomationWorkflows(): Promise<{ items: AutomationWorkflow[]; total: number }> {
  return request.get('/api/v1/automation/workflows')
}

export async function getAutomationWorkflow(id: number): Promise<AutomationWorkflowDetail> {
  return request.get(`/api/v1/automation/workflows/${id}`)
}

export async function createAutomationWorkflow(data: Pick<AutomationWorkflow, 'key' | 'name' | 'category' | 'description'>): Promise<AutomationWorkflowDetail> {
  return request.post('/api/v1/automation/workflows', data)
}

export async function updateAutomationWorkflow(id: number, data: Pick<AutomationWorkflow, 'name' | 'category' | 'description' | 'enabled'>): Promise<AutomationWorkflow> {
  return request.put(`/api/v1/automation/workflows/${id}`, data)
}

export async function deleteAutomationWorkflow(id: number): Promise<{ deleted: boolean; archived: boolean }> {
  return request.delete(`/api/v1/automation/workflows/${id}`)
}

export async function saveAutomationDraft(id: number, definition: AutomationDefinition): Promise<{ version: AutomationVersion; validation: AutomationValidation }> {
  return request.put(`/api/v1/automation/workflows/${id}/draft`, { definition })
}

export async function publishAutomationWorkflow(id: number): Promise<{ version: AutomationVersion; validation: AutomationValidation }> {
  return request.post(`/api/v1/automation/workflows/${id}/publish`)
}

export async function startAutomationRun(id: number, input: Record<string, unknown>): Promise<{ run: AutomationRun; steps: AutomationStepRun[]; duplicate: boolean }> {
  return request.post(`/api/v1/automation/workflows/${id}/runs`, { trigger_type: 'manual', input })
}

export async function getAutomationRuns(workflowId?: number): Promise<{ items: AutomationRun[]; total: number }> {
  return request.get('/api/v1/automation/runs', { params: { workflow_id: workflowId, limit: 100 } })
}

export async function getAutomationRun(id: number): Promise<{ run: AutomationRun; steps: AutomationStepRun[] }> {
  return request.get(`/api/v1/automation/runs/${id}`)
}

export async function cancelAutomationRun(id: number): Promise<{ run: AutomationRun; steps: AutomationStepRun[] }> {
  return request.post(`/api/v1/automation/runs/${id}/cancel`)
}

export async function retryAutomationRun(id: number): Promise<{ run: AutomationRun; steps: AutomationStepRun[] }> {
  return request.post(`/api/v1/automation/runs/${id}/retry`)
}
