import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { createMemoryHistory, createRouter } from 'vue-router'
import { describe, expect, it } from 'vitest'
import { routes } from '../src/router/routes'

const adminRoute = routes.find((route) => route.path === '/admin')
const adminChildren = (adminRoute?.children || [])
const navigation = JSON.parse(readFileSync(resolve(process.cwd(), '../configs/ui-navigation/admin.json'), 'utf8')) as {
  items: Array<{ children?: Array<{ path?: string }> }>
}
const deploymentTemplate = readFileSync(resolve(process.cwd(), '../deploy/binary/nginx-container.conf'), 'utf8')
const strippedTemplate = readFileSync(resolve(process.cwd(), '../deploy/binary/nginx-caddy-stripped.conf.example'), 'utf8')

describe('asset management routing', () => {
  it('uses a business route that is separate from the Vite assets directory', () => {
    const routePaths = adminChildren.map((route) => route.path)
    expect(routePaths).toContain('/asset-management')
    expect(routePaths).toContain('/asset-management/clusters/:id')
    expect(routePaths).toContain('/asset-management/nodes/:id')
    expect(routePaths).not.toContain('/assets')
    expect(routePaths.some((path) => path.startsWith('/assets/'))).toBe(false)

    const operations = navigation.items.find((item) => item.children?.some((child) => child.path === '/asset-management'))
    expect(operations?.children?.some((child) => child.path === '/asset-management')).toBe(true)
  })

  it('resolves direct and detail navigation without claiming static asset URLs', async () => {
    const router = createRouter({ history: createMemoryHistory(), routes })
    for (const path of ['/asset-management', '/asset-management/clusters/1', '/asset-management/nodes/1']) {
      expect(router.resolve(path).matched.length).toBeGreaterThan(0)
    }
    expect(router.resolve('/assets').matched).toHaveLength(0)
    expect(router.resolve('/assets/index.js').matched).toHaveLength(0)
  })

  it('keeps both deployment topologies on generic SPA/static rules', () => {
    expect(deploymentTemplate).toContain('location /ops/')
    expect(deploymentTemplate).toContain('try_files $uri $uri/ /ops/index.html;')
    expect(deploymentTemplate).not.toContain('location = /ops/assets')

    expect(strippedTemplate).toContain('location /assets/')
    expect(strippedTemplate).toContain('try_files $uri $uri/ /index.html;')
    expect(strippedTemplate).not.toContain('location = /assets')
  })

  it('keeps the Caddy strip-prefix contract unambiguous', () => {
    const stripOpsPrefix = (path: string) => path.replace(/^\/ops(?=\/|$)/, '') || '/'
    expect(stripOpsPrefix('/ops/asset-management')).toBe('/asset-management')
    expect(stripOpsPrefix('/ops/asset-management/clusters/1')).toBe('/asset-management/clusters/1')
    expect(stripOpsPrefix('/ops/assets/index.js')).toBe('/assets/index.js')
  })
})
