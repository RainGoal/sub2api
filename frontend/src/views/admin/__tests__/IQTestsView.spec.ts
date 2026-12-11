import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { iqTestsAPI, type IQRun } from '@/api/admin/iqTests'
import messages from '@/i18n/locales/en/admin/iqTests'
import IQTestsView from '../IQTestsView.vue'

vi.mock('vue-router', () => ({ useRoute: () => ({ query: {} }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('@/api/admin/iqTests', async importOriginal => ({
  ...await importOriginal<typeof import('@/api/admin/iqTests')>(),
  iqTestsAPI: { listRuns: vi.fn(), listPrompts: vi.fn() }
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
  })

  afterEach(() => {
    vi.restoreAllMocks()
    vi.useRealTimers()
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
})
