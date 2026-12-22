import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '@/api/client'
import { adminAPI } from '@/api/admin'
import common from '@/i18n/locales/en/common'
import messages from '@/i18n/locales/en/admin/timeoutIsolation'
import GroupTimeoutPolicyModal from '@/components/admin/timeoutIsolation/GroupTimeoutPolicyModal.vue'
import TimeoutIsolationView from '../TimeoutIsolationView.vue'

vi.mock('@/api/client', () => ({ apiClient: { get: vi.fn(), put: vi.fn(), post: vi.fn() } }))
vi.mock('@/api/admin', () => ({ adminAPI: { accounts: { list: vi.fn() } } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('vue-router', () => ({
  useRoute: () => ({ query: { group_id: '7' } }),
  RouterLink: { template: '<a><slot /></a>' }
}))

enableAutoUnmount(afterEach)
const global = {
  plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: { ...common, admin: messages } } })],
  stubs: { teleport: true, transition: false }
}
const policy = {
  group_id: 7, revision: 15, enabled: false, timeout_seconds: 30, high_timeout_seconds: 120, max_switches: 1,
  total_seconds: 300, isolate: false, window_minutes: 5, threshold: 3, cooldown_minutes: 5, recovery_mode: 'auto',
  recovery_cron: '*/5 * * * *', passes: 2, max_probes: 12, max_minutes: 60, notify: false,
  overrides: { 3: 'deny', 78: 'allow' }
}
const row = {
  id: 19, group_id: 7, account_id: 3, account_name: 'A', group_name: 'G', model: 'demo', status: 'active',
  started_at: '2026-01-01T08:00:00Z', failures: 3, probes: 1, passes: 1, required_passes: 2, last_ms: 1100,
  schedulable: false, blockers: ['timeout'], reason: 'threshold'
}
const stats = { timeouts: 3, switches: 2, saved: 1, isolated: 1, recovered: 0, relapses: 0, probe_cost: 0.00004 }
const data = { items: [row], stats, total: 1, page: 1, page_size: 20 }
const get = vi.mocked(apiClient.get)
const put = vi.mocked(apiClient.put)
const post = vi.mocked(apiClient.post)
beforeEach(() => {
  vi.resetAllMocks()
  vi.mocked(adminAPI.accounts.list).mockResolvedValue({
    items: [{ id: 3, name: 'A' }, { id: 4, name: 'B' }], total: 2
  } as Awaited<ReturnType<typeof adminAPI.accounts.list>>)
})

async function openPolicy() {
  get.mockResolvedValueOnce({ data: policy })
  const wrapper = mount(GroupTimeoutPolicyModal, { global, props: { group: { id: 7, name: 'G' } } })
  await flushPromises()
  return wrapper
}

describe('group timeout policy', () => {
  it('displays the saved replay mode, explains inactive limits and submits the new choice', async () => {
    get.mockResolvedValueOnce({ data: { ...policy, large_request_replay_mode: 'observe' } })
    const wrapper = mount(GroupTimeoutPolicyModal, { global, props: { group: { id: 7, name: 'G' } } })
    await flushPromises()
    const mode = wrapper.get<HTMLSelectElement>('[name=large_request_replay_mode]')
    expect(mode.element.value).toBe('observe')
    expect(mode.findAll('option').map(o => o.element.value)).toEqual(['legacy', 'observe', 'enabled'])
    expect(wrapper.text()).toContain('cannot switch accounts')
    await wrapper.get('[name=enabled]').setValue(true)
    expect(wrapper.text()).not.toContain('cannot switch accounts')
    await mode.setValue('enabled')
    await wrapper.get('[name=max_switches]').setValue('0')
    expect(wrapper.text()).toContain('cannot switch accounts')
    expect(wrapper.text()).toContain('may still charge')
    put.mockResolvedValueOnce({ data: {} })
    await wrapper.get('form').trigger('submit')
    expect(put).toHaveBeenCalledWith('/admin/timeout-isolation/groups/7', expect.objectContaining({
      large_request_replay_mode: 'enabled', revision: 15, max_switches: 0
    }))
  })

  it('supports a zero minimum and rejects fractions even with manual recovery', async () => {
    get.mockResolvedValueOnce({ data: { ...policy, enabled: true, min_available: 2, base_available: 1, recovery_mode: 'manual' } })
    const wrapper = mount(GroupTimeoutPolicyModal, { global, props: { group: { id: 7, name: 'G' } } })
    await flushPromises()
    expect(wrapper.text()).toContain('candidate count (1)')
    const minimum = wrapper.get('[name=min_available]')
    await minimum.setValue('1.5')
    await wrapper.get('form').trigger('submit')
    expect(put).not.toHaveBeenCalled()
    await minimum.setValue('0')
    put.mockResolvedValueOnce({ data: {} })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(put).toHaveBeenCalledWith('/admin/timeout-isolation/groups/7', expect.objectContaining({ min_available: 0 }))
    expect(put.mock.calls[0][1]).not.toHaveProperty('base_available')
  })

  it('preserves zero switches, revision and off-page overrides, and deletes inherited entries', async () => {
    const wrapper = await openPolicy()
    expect(get).toHaveBeenCalledWith('/admin/timeout-isolation/groups/7')
    expect(adminAPI.accounts.list).toHaveBeenCalledWith(1, 10, expect.objectContaining({ group: '7', lite: '1' }))
    expect(wrapper.text()).toContain('existing global rules')
    expect(wrapper.find('[name=large_request_replay_mode]').exists()).toBe(false)
    await wrapper.get('[name=enabled]').setValue(true)
    await wrapper.get('[name=max_switches]').setValue('0')
    await wrapper.get('[name=override-3]').setValue('')
    await wrapper.get('[name=override-4]').setValue('allow')
    await wrapper.get('[name=notify]').setValue(true)
    let finish!: () => void
    put.mockReturnValueOnce(new Promise(resolve => { finish = () => resolve({ data: policy }) }))
    await wrapper.get('#timeout-policy').trigger('submit')
    await wrapper.get('#timeout-policy').trigger('submit')
    expect(put).toHaveBeenCalledTimes(1)
    expect(put).toHaveBeenCalledWith('/admin/timeout-isolation/groups/7', {
      ...policy, enabled: true, max_switches: 0, notify: true, overrides: { 4: 'allow', 78: 'allow' }
    })
    finish()
    await flushPromises()
    expect(wrapper.emitted('close')).toHaveLength(1)
  })

  it('validates automatic limits and five-field cron, with manual mode independent of the schedule', async () => {
    const wrapper = await openPolicy()
    const submit = wrapper.get('#timeout-policy')
    for (const [field, invalid, valid] of [['max_minutes', '5', '60'], ['max_probes', '1', '12'], ['recovery_cron', '* * * *', '* * * * *']]) {
      await wrapper.get('[name=' + field + ']').setValue(invalid)
      await submit.trigger('submit')
      expect(wrapper.find('[role=alert]').exists()).toBe(true)
      expect(put).not.toHaveBeenCalled()
      await wrapper.get('[name=' + field + ']').setValue(valid)
    }
    await wrapper.get('[name=recovery_mode]').setValue('manual')
    expect(wrapper.find('[name=recovery_cron]').exists()).toBe(false)
    put.mockRejectedValueOnce({ status: 409 })
    await submit.trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('Refresh')
    await submit.trigger('submit')
    expect(put).toHaveBeenCalledTimes(1)
    expect(wrapper.emitted('close')).toBeUndefined()
  })
})

describe('timeout isolation monitoring', () => {
  it('shows separate historical protection decisions with no recovery actions', async () => {
    const event = { ...row, at: row.started_at, reason: 'min_available', remaining: 0, revision: 1,
      limited_model: 'sol', min_available: 2 }
    get.mockResolvedValueOnce({ data: { ...data, stats: { ...stats, protected_count: 1, capacity_unknown_count: 1 } } }).mockResolvedValueOnce({ data: {
      ...data, items: [event, { ...event, id: 20, reason: 'capacity_unknown', remaining: null }]
    } })
    const wrapper = mount(TimeoutIsolationView, { global })
    await flushPromises()
    await wrapper.get('[data-tab=protection]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('0 accounts for sol')
    expect(wrapper.text()).toContain('Capacity could not be verified')
    expect(wrapper.find('[data-action]').exists()).toBe(false)
    get.mockResolvedValueOnce({ data: { ...data, items: [], total: 0 } })
    await wrapper.get('[name=decision]').setValue('capacity_unknown')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(get).toHaveBeenLastCalledWith('/admin/timeout-isolation/protection-events', {
      params: expect.objectContaining({ group_id: 7, reason: 'capacity_unknown', page: 1 })
    })
    expect(wrapper.text()).toContain('No matching records')
  })

  it('uses applied filters, prevents duplicate actions and shows other blockers after release', async () => {
    get.mockResolvedValueOnce({ data }).mockResolvedValueOnce({ data })
    const wrapper = mount(TimeoutIsolationView, { global })
    await flushPromises()
    expect(wrapper.find('[data-tab=protection]').exists()).toBe(false)
    expect(wrapper.text()).toContain('50%')
    await wrapper.get('[name=account_id]').setValue(3)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    await wrapper.get('[name=account_id]').setValue(5)
    let finish!: () => void
    post.mockReturnValueOnce(new Promise(resolve => { finish = () => resolve({ data: { success: true } }) }))
    const button = wrapper.get('[data-action=release]')
    await button.trigger('click')
    await button.trigger('click')
    expect(post).toHaveBeenCalledTimes(1)
    expect(post).toHaveBeenCalledWith('/admin/timeout-isolation/cases/19/release')
    get.mockResolvedValueOnce({ data: { ...data, items: [{ ...row, status: 'released', blockers: ['manual'] }] } })
    finish()
    await flushPromises()
    expect(get).toHaveBeenLastCalledWith('/admin/timeout-isolation/cases', {
      params: { group_id: 7, account_id: 3, page: 1, page_size: 20 }
    })
    expect(wrapper.get('article').text()).toContain('Manually stopped')
    expect(wrapper.get('article').text()).toContain('Unavailable')
    expect(wrapper.find('[data-action]').exists()).toBe(false)
  })

  it('displays switch targets, measured token counts, zero cost and unknown cost separately', async () => {
    const event = { at: row.started_at, account_id: 3, request_id: 'test-request', reason: '' }
    get.mockResolvedValueOnce({ data }).mockResolvedValueOnce({ data: { ...row, events: [
      { ...event, kind: 'switch', next_account_id: 44 },
      { ...event, kind: 'probe_fail', elapsed_ms: 30000, cost: null },
      { ...event, kind: 'probe_pass', reason: 'input_tokens=23 output_tokens=4 cached_tokens=0', cost: 0 }
    ] } })
    const wrapper = mount(TimeoutIsolationView, { global })
    await flushPromises()
    await wrapper.get('article button').trigger('click')
    await flushPromises()
    expect(get).toHaveBeenLastCalledWith('/admin/timeout-isolation/cases/19')
    const text = wrapper.get('[role=dialog]').text()
    for (const part of ['#44', 'test-request', '30000 ms', '23 in, 4 out', 'Usage unknown', 'Retest cost Unknown', '$0.00']) {
      expect(text).toContain(part)
    }
  })

  it('shows full administrator requirements on 403 without exposing case actions', async () => {
    get.mockRejectedValueOnce({ status: 403 })
    const wrapper = mount(TimeoutIsolationView, { global })
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('full administrators')
    expect(wrapper.find('[data-action]').exists()).toBe(false)
  })
})
