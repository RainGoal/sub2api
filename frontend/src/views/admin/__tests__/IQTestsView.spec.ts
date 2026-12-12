import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { iqTestsAPI, type IQGroupOverviewItem, type IQRun } from '@/api/admin/iqTests'
import messages from '@/i18n/locales/en/admin/iqTests'
import IQTestsView from '../IQTestsView.vue'

const query = vi.hoisted(() => ({} as Record<string, string>))
vi.mock('vue-router', () => ({ useRoute: () => ({ query }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('@/api/admin/iqTests', async importOriginal => ({
  ...await importOriginal<typeof import('@/api/admin/iqTests')>(),
  iqTestsAPI: { listRuns: vi.fn(), listPrompts: vi.fn(), getOverview: vi.fn(), getRun: vi.fn() }
}))

const running: IQRun = {
  id: 42, target_type: 'group', group_id: 7, requested_model: 'example', status: 'running',
  is_public: false, started_at: '2026-01-01T00:00:00Z'
}
const page = { items: [running], total: 1, page: 1, page_size: 20 }

function mountView() {
  return mount(IQTestsView, {
    global: {
      plugins: [createI18n({
        legacy: false, locale: 'en',
        messages: { en: { admin: messages, common: {
          actions: 'Actions', all: 'All', delete: 'Delete', loading: 'Loading',
          status: 'Status', search: 'Search', reset: 'Reset'
        } } }
      })],
      stubs: {
        AppLayout: { template: '<main><slot /></main>' },
        BaseDialog: true,
        ConfirmDialog: true,
        IQScheduleList: true
      }
    }
  })
}

describe('IQ test records', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    vi.useFakeTimers()
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    vi.mocked(iqTestsAPI.listPrompts).mockResolvedValue([])
    vi.mocked(iqTestsAPI.listRuns).mockResolvedValue(page)
    vi.mocked(iqTestsAPI.getOverview).mockResolvedValue([])
  })

  afterEach(() => {
    delete query.run_id
    vi.restoreAllMocks()
    vi.useRealTimers()
  })

  it('opens the source run linked from an IQ notification', async () => {
    query.run_id = '42'
    vi.mocked(iqTestsAPI.getRun).mockResolvedValue(running)
    const wrapper = mountView()
    await flushPromises()
    expect(iqTestsAPI.getRun).toHaveBeenCalledWith(42)
    wrapper.unmount()
  })

  it('refreshes running records without hiding the table and stops on a terminal result', async () => {
    let finish: (value: typeof page) => void = () => undefined
    vi.mocked(iqTestsAPI.listRuns).mockResolvedValueOnce(page)
      .mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.get('tbody').text()).toContain('Running')

    await vi.advanceTimersByTimeAsync(4000)
    expect(iqTestsAPI.listRuns).toHaveBeenCalledTimes(2)
    expect(wrapper.get('tbody').text()).toContain('#42')
    finish({ ...page, items: [{ ...running, status: 'success' }] })
    await flushPromises()
    expect(wrapper.get('tbody').text()).toContain('Success')
    await vi.advanceTimersByTimeAsync(8000)
    expect(iqTestsAPI.listRuns).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('cancels an in-flight refresh on tab switch and stops polling on unmount', async () => {
    let complete: (value: typeof page) => void = () => undefined
    vi.mocked(iqTestsAPI.listRuns).mockResolvedValueOnce(page)
      .mockImplementationOnce(() => new Promise(resolve => { complete = resolve }))
    const wrapper = mountView()
    await flushPromises()
    await vi.advanceTimersByTimeAsync(4000)
    const signal = vi.mocked(iqTestsAPI.listRuns).mock.calls[1][1]
    await wrapper.findAll('[role="tab"]')[2].trigger('click')
    expect(signal?.aborted).toBe(true)
    complete(page)
    await vi.advanceTimersByTimeAsync(8000)
    expect(iqTestsAPI.listRuns).toHaveBeenCalledTimes(2)
    await wrapper.findAll('[role="tab"]')[0].trigger('click')
    await flushPromises()
    expect(iqTestsAPI.listRuns).toHaveBeenCalledTimes(3)
    wrapper.unmount()
    await vi.advanceTimersByTimeAsync(8000)
    expect(iqTestsAPI.listRuns).toHaveBeenCalledTimes(3)
  })

  it('renders health and trend data and filters to the clicked group, model, and prompt', async () => {
    const overview: IQGroupOverviewItem = {
      group_id: 7, requested_model: 'example', prompt_id: 12, prompt_name: 'Draw a bicycle',
      latest_run_id: 42, latest_score: 46.5, effective_verdict: 'degraded', average_score: 72,
      baseline_delta: -25.5, consecutive_degraded: 2, alert: true,
      scores: [
        { score: 86, finished_at: '2026-01-01T00:00:00Z' },
        { score: 46.5, finished_at: '2026-01-02T00:00:00Z' }
      ]
    }
    vi.mocked(iqTestsAPI.getOverview).mockResolvedValue([overview])
    const wrapper = mountView()
    await flushPromises()
    const card = wrapper.get('section[aria-labelledby="iq-overview-title"] button')
    expect(card.text()).toContain('Group #7 · example')
    expect(card.text()).toContain('Draw a bicycle')
    expect(card.text()).toContain('46.5')
    expect(card.text()).toContain('Degradation alert')
    expect(card.text()).toContain('Baseline difference: -25.5')
    expect(card.get('[role="img"]').attributes('aria-label')).toBe('Recent scores, oldest first: 86, 46.5')
    await card.trigger('click')
    await flushPromises()
    expect(iqTestsAPI.listRuns).toHaveBeenLastCalledWith({
      group_id: 7, model: 'example', prompt_id: 12, page: 1, page_size: 20
    }, expect.any(AbortSignal))
    wrapper.unmount()
  })

  it('refreshes pending judge results and applies an automatic verdict filter independently', async () => {
    const pending: IQRun = { ...running, status: 'success', judge_status: 'pending', auto_score: 76, auto_verdict: 'normal' }
    const judged: IQRun = { ...pending, judge_status: 'completed', auto_score: 35, auto_verdict: 'degraded', admin_verdict: 'excellent' }
    vi.mocked(iqTestsAPI.listRuns).mockResolvedValueOnce({ ...page, items: [pending] })
      .mockResolvedValue({ ...page, items: [judged] })
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.get('tbody').text()).toContain('Queued')
    await vi.advanceTimersByTimeAsync(4000)
    expect(wrapper.get('tbody').text()).toContain('Scored')
    expect(wrapper.get('tbody').text()).toContain('Degraded')
    expect(wrapper.get('tbody').text()).toContain('Excellent')
    await vi.advanceTimersByTimeAsync(8000)
    expect(iqTestsAPI.listRuns).toHaveBeenCalledTimes(2)

    const autoFilter = wrapper.findAll('label').find(label => label.text().startsWith('Automatic verdict'))
    await autoFilter?.get('select').setValue('degraded')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(iqTestsAPI.listRuns).toHaveBeenLastCalledWith({ auto_verdict: 'degraded', page: 1, page_size: 20 }, expect.any(AbortSignal))
    wrapper.unmount()
  })
})
