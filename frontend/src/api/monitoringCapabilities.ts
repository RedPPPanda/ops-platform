import request from './request'

export type MonitoringCapabilityValueType = 'number' | 'string' | 'boolean' | string

export interface MonitoringCapabilityObject {
  key: string
  display_name: string
  identity_fields: string[]
  dimension_fields?: string[]
  display_fields?: string[]
}

export interface MonitoringCapabilityMetric {
  key: string
  display_name: string
  object_type: string
  value_type: MonitoringCapabilityValueType
  unit?: string
  semantic_type?: string
  operators: string[]
  aggregations?: string[]
  dimensions?: string[]
  filterable: boolean
  groupable: boolean
}

export interface MonitoringAdvancedParameter {
  key: string
  display_name: string
  value_type: MonitoringCapabilityValueType
  unit?: string
  description?: string
}

export interface MonitoringCapabilityCatalog {
  contract_version: string
  provider_key: string
  version: string
  objects: MonitoringCapabilityObject[]
  metrics: MonitoringCapabilityMetric[]
  advanced_parameters?: MonitoringAdvancedParameter[]
}

export interface MonitoringCapabilitiesResponse {
  contract_version: string
  items: MonitoringCapabilityCatalog[]
}

export async function getMonitoringCapabilities(): Promise<MonitoringCapabilitiesResponse> {
  return request.get('/api/v1/monitoring/capabilities')
}
