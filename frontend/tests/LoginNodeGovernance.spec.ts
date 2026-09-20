import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'

const mocks = vi.hoisted(() => ({
  getLoginNodeGovernance: vi.fn(),
}))

vi.mock('../src/api/loginNodeGovernance', () => ({ getLoginNodeGovernance: mocks.getLoginNodeGovernance }))

import LoginNodeGovernance from '../src/views/LoginNodeGovernance.vue'

describe('LoginNodeGovernance', () => {
  beforeEach(() => {
    mocks.getLoginNodeGovernance.mockResolvedValue({
      summary: {
        node_count: 1, healthy_node_count: 1, auto_cleanup_nodes: 1, observe_only_nodes: 0,
        violating_users: 1, max_cpu_percent: 18.5, max_memory_percent: 12.3,
        successful_cleanups: 17, failed_cleanups: 2, skipped_cleanups: 1,
        last_cleanup_at: '2026-09-01T08:00:00Z', last_cleanup_result: 'success',
        last_cleanup_reason: 'exited_after_term', last_successful_cleanup_at: '2026-09-01T08:00:00Z',
      },
      nodes: [{
        cluster_code: 'hanhai22', hostname: 'hanhai22-01', instance: 'hanhai22-01:9108',
        action_mode: 'kill', audit_enabled: true, script_status: 'healthy',
        last_run_at: '2026-09-01T08:00:00Z', observed_at: '2026-09-01T08:00:30Z',
        cpu_percent: 18.5, cpu_threshold_percent: 50, memory_percent: 12.3,
        memory_threshold_percent: 30, violating_users: 1,
        successful_cleanups: 17, failed_cleanups: 2, skipped_cleanups: 1,
        last_cleanup_at: '2026-09-01T08:00:00Z', last_cleanup_result: 'success',
        last_cleanup_reason: 'exited_after_term', last_successful_cleanup_at: '2026-09-01T08:00:00Z',
      }],
      violations: [{
        cluster_code: 'hanhai22', hostname: 'hanhai22-01', username: 'user-a', uid: '1001',
        reasons: ['user_cpu'], cpu_percent: 73, memory_percent: 10, process_count: 4,
        total_process_count: 4, actionable_process_count: 3,
        duration_seconds: 300, observed_at: '2026-09-01T08:00:30Z',
      }],
      processes: [{
        cluster_code: 'hanhai22', hostname: 'hanhai22-01', username: 'user-a', uid: '1001',
        command: 'python train.py', process_count: 12, cpu_core_percent: 240,
        cpu_host_percent: 6, memory_percent: 8, rss_bytes: 2147483648,
        observed_at: '2026-09-01T08:00:30Z',
      }],
      violation_history: [{
        cluster_code: 'hanhai22', hostname: 'hanhai22-01', username: 'user-a', uid: '1001',
        reasons: ['user_cpu'], started_at: '2026-09-01T07:55:00Z', ended_at: '2026-09-01T08:00:00Z',
        sample_count: 6, max_cpu_percent: 82, max_memory_percent: 12, max_duration_seconds: 180,
        max_total_processes: 12, max_actionable_processes: 9, handled_at: '2026-09-01T08:00:01Z',
      }],
      cleanup_history: [{
        cluster_code: 'hanhai22', hostname: 'hanhai22-01', action_at: '2026-09-01T08:00:01Z',
        result: 'success', reason: 'exited_after_term',
      }],
      history_started_at: '2026-08-25T08:00:00Z',
      status: 'normal', message: '', generated_at: '2026-09-01T08:01:00Z',
    })
  })

  afterEach(() => { document.body.innerHTML = '' })

  it('shows current governance state but does not present violations as kill history', async () => {
    const wrapper = mount(LoginNodeGovernance, { attachTo: document.body, global: { plugins: [ElementPlus] } })
    await flushPromises()
    const text = wrapper.text()
	expect(text).toContain('登录节点治理')
	expect(text).toContain('Kill 模式节点')
    expect(text).toContain('1 / 1')
    expect(text).toContain('user-a')
	expect(text).toContain('CPU 使用超限')
	expect(text).toContain('当前进程详情（已按用户和命令汇总，共 1 行）')
	expect(text).toContain('自动处置统计')
	expect(text).toContain('累计成功自动处置')
	expect(text).toContain('TERM 后已退出')
	expect(text).toContain('成功处置只认 action=cleanup、result=success')
	expect(text).toContain('违规历史')
	expect(text).toContain('已自动处置')
	expect(text).toContain('自动处置记录')
	expect(text).not.toContain('history-user')
	expect(text).not.toContain('页面中的“自动清理”')
    wrapper.unmount()
  })
})
