import request from './request'

export interface NavigationItem {
  key: string
  title: string
  path?: string
  icon?: string
  component_key?: string
  permissions?: string[]
  order?: number
  enabled: boolean
  children?: NavigationItem[]
}

export interface NavigationResponse {
  portal: string
  version: number
  features?: Record<string, boolean>
  items: NavigationItem[]
}

export function getNavigation(portal = 'admin') {
  return request.get('/api/v1/system/ui/navigation', { params: { portal } }) as Promise<NavigationResponse>
}
