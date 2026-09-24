import { describe, expect, it } from 'vitest'
import { filterVisibleOperationalClusters } from '../src/utils/clusterVisibility'
import { nodeDisplayAddress, nodeDisplayName } from '../src/utils/nodeDisplay'

describe('cluster visibility and node display', () => {
  it('hides the legacy local-cluster from operational choices', () => {
    const clusters = [
      { id: 2, code: 'local-cluster' },
      { id: 3, code: 'infrastructure' },
      { id: 4, code: 'ai' },
      { id: 5, code: 'hpc' },
    ]

    expect(filterVisibleOperationalClusters(clusters).map((item) => item.code)).toEqual([
      'infrastructure',
      'ai',
      'hpc',
    ])
  })

  it('uses description for the friendly node name and hostname as fallback', () => {
    expect(nodeDisplayName({ description: 'ai-node01', hostname: '192.168.100.172' })).toBe('ai-node01')
    expect(nodeDisplayName({ description: '  ', hostname: '192.168.100.172' })).toBe('192.168.100.172')
  })

  it('uses management_ip for the secondary address and hostname as fallback', () => {
    expect(nodeDisplayAddress({ management_ip: '192.168.100.172', hostname: '192.168.100.172' })).toBe('192.168.100.172')
    expect(nodeDisplayAddress({ management_ip: '', hostname: '192.168.100.172' })).toBe('192.168.100.172')
  })
})
