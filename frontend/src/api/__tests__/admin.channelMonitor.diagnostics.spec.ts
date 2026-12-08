import { beforeEach, describe, expect, it, vi } from 'vitest'

const { get, post } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))

vi.mock('@/api/client', () => ({ apiClient: { get, post } }))

import { channelMonitorAPI } from '@/api/admin/channelMonitor'

describe('admin channel monitor diagnostics API', () => {
  beforeEach(() => {
    get.mockReset()
    post.mockReset()
  })

  it('passes model, window, status, limit and abort signal to the monitor endpoint', async () => {
    const diagnostic = { version: 1, cause_code: 'error_all_candidates_failed' }
    const data = { items: [{ diagnostic }] }
    get.mockResolvedValue({ data })
    const signal = new AbortController().signal
    const params = { model: 'gpt-4o', window: '7d', status: 'error', limit: 100 } as const

    expect(await channelMonitorAPI.getDiagnostics(42, params, { signal })).toBe(data)
    expect(get).toHaveBeenCalledWith('/admin/channel-monitors/42/diagnostics', { params, signal })
  })

  it('passes ranking options to the admin endpoint', async () => {
    const data = { items: [{ account_id: 3, affected_monitors: [{ id: 42, name: 'Primary' }] }] }
    get.mockResolvedValue({ data })
    const params = { window: '6h', limit: 10 } as const

    expect(await channelMonitorAPI.listUnstableAccounts(params)).toBe(data)
    expect(get).toHaveBeenCalledWith('/admin/channel-monitors/unstable-accounts', { params, signal: undefined })
  })

  it('allows the full probe budget and retains optional diagnostics on run results', async () => {
    const results = [
      { model: 'primary', diagnostic: { version: 1, cause_code: 'operational' } },
      { model: 'secondary' },
    ]
    post.mockResolvedValue({ data: { results } })

    expect(await channelMonitorAPI.runNow(42)).toEqual({ results })
    expect(post).toHaveBeenCalledWith('/admin/channel-monitors/42/run', undefined, { timeout: 150_000 })
  })
})
