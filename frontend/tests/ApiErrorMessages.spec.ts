import { describe, expect, it } from 'vitest'
import type { DataSourceDiscoverResult } from '../src/api/datasources'
import {
  deleteClusterErrorMessage,
  discoverDataSourceErrorMessage,
  discoverDataSourceResultMessage,
} from '../src/utils/apiErrors'

describe('API business error messages', () => {
  it('preserves a clear unbound data source reason', () => {
    expect(discoverDataSourceErrorMessage({
      response: { status: 400, data: { error: 'data source has no bound clusters' } },
    })).toBe('当前数据源尚未绑定集群，请先编辑数据源并选择关联集群。')
  })

  it('does not replace an upstream discovery error with a generic message', () => {
    expect(discoverDataSourceErrorMessage({
      response: { status: 502, data: { error: 'prometheus returned status 503' } },
    })).toBe('Prometheus 查询失败：prometheus returned status 503')
  })

  it('shows diagnostics when Prometheus returns no usable nodes', () => {
    const result: DataSourceDiscoverResult = {
      data_source_id: 1,
      clusters: [{
        cluster_id: 1,
        code: 'local-cluster',
        created: 0,
        updated: 0,
        total: 0,
        diagnostics: {
          query: 'node_ext_exporter_collector_up{cluster="local-cluster"}',
          prometheus_result_count: 1,
          recognized_node_count: 0,
          discarded_result_count: 1,
        },
      }],
    }
    expect(discoverDataSourceResultMessage(result)).toEqual({
      type: 'warning',
      message: 'Prometheus 查询成功，但未识别到可用节点。请检查集群标签、发现查询和节点标识标签配置。',
    })
  })

  it('keeps the normal discovery success message', () => {
    const result: DataSourceDiscoverResult = {
      data_source_id: 1,
      clusters: [{
        cluster_id: 1,
        code: 'local-cluster',
        created: 2,
        updated: 1,
        total: 3,
        diagnostics: {
          query: 'up{cluster="local-cluster"}',
          prometheus_result_count: 3,
          recognized_node_count: 3,
          discarded_result_count: 0,
        },
      }],
    }
    expect(discoverDataSourceResultMessage(result)).toEqual({ type: 'success', message: '已新增 2 个节点，更新 1 个节点' })
  })

  it('shows cluster deletion dependencies from a 409 response', () => {
    expect(deleteClusterErrorMessage({
      response: {
        status: 409,
        data: {
          error: 'cluster has dependent records',
          dependencies: [
            { resource: '平台变量历史采样', count: 123 },
            { resource: '数据源绑定', count: 1 },
          ],
        },
      },
    })).toBe('该集群仍有关联数据，暂时无法删除。关联资源：平台变量历史采样：123；数据源绑定：1')
  })
})
