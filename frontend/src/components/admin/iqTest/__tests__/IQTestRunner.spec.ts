import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import IQTestRunner from '../IQTestRunner.vue'
import { iqTestsAPI, type IQRun } from '@/api/admin/iqTests'
import { adminAPI } from '@/api/admin'
import messages from '@/i18n/locales/en/admin/iqTests'

vi.mock('@/api/admin', () => ({
  adminAPI: { accounts: { getAvailableModels: vi.fn() }, groups: { getModelAllowlistCandidates: vi.fn() } }
}))
vi.mock('@/api/admin/iqTests', async importOriginal => ({
  ...await importOriginal<typeof import('@/api/admin/iqTests')>(),
  iqTestsAPI: {
    getSettings: vi.fn(),
    listPrompts: vi.fn(),
    listRuns: vi.fn(),
    runAccount: vi.fn(),
    runGroup: vi.fn()
  }
}))

function runner(type: 'account' | 'group') {
  return mount(IQTestRunner, {
    props: { show: true, target: { type, id: 23, name: 'Test target' } },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: { admin: messages, common: { loading: 'Loading', save: 'Save' } } } })],
      stubs: { BaseDialog: { template: '<div><slot /></div>' }, RouterLink: true }
    }
  })
}

const result: IQRun = {
  id: 15, target_type: 'account', requested_model: 'model-a', status: 'success',
  is_public: false, started_at: '2026-01-01T00:00:00Z', response_text: 'Final output'
}

describe('IQ test runner', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    vi.mocked(iqTestsAPI.getSettings).mockResolvedValue({
      iq_test_enabled: true,
      iq_test_public_enabled: false,
      iq_test_public_require_auth: true
    })
    vi.mocked(iqTestsAPI.listPrompts).mockResolvedValue([])
    vi.mocked(iqTestsAPI.listRuns).mockResolvedValue({ items: [], total: 0, page: 1, page_size: 5 })
    vi.mocked(adminAPI.accounts.getAvailableModels).mockResolvedValue([{ id: 'model-a', display_name: 'Model A', type: 'model', created_at: '' }])
    vi.mocked(adminAPI.groups.getModelAllowlistCandidates).mockResolvedValue(['model-a'])
  })

  it('shows escaped live output, prevents duplicate submission, and displays the persisted result', async () => {
    let complete: (result: IQRun) => void = () => undefined
    vi.mocked(iqTestsAPI.runAccount).mockImplementation((_id, _request, onEvent) => {
      onEvent({ type: 'content', text: '<script>chunk</script>' })
      return new Promise(resolve => { complete = resolve })
    })
    const wrapper = runner('account')
    await flushPromises()
    await wrapper.get('textarea').setValue('Summarize this text')
    await wrapper.get('form').trigger('submit')
    await wrapper.get('form').trigger('submit')
    expect(iqTestsAPI.runAccount).toHaveBeenCalledTimes(1)
    expect(wrapper.get('pre').text()).toBe('<script>chunk</script>')
    expect(wrapper.find('script').exists()).toBe(false)
    complete(result)
    await flushPromises()
    expect(wrapper.text()).toContain('#15')
    expect(wrapper.text()).toContain('Final output')
    expect(iqTestsAPI.listRuns).toHaveBeenCalledTimes(2)
  })

  it('loads group models and sends the group target through the captured endpoint', async () => {
    vi.mocked(iqTestsAPI.runGroup).mockResolvedValue({ ...result, target_type: 'group', group_id: 23 })
    const wrapper = runner('group')
    await flushPromises()
    await wrapper.get('textarea').setValue('Draw a bicycle')
    await wrapper.findAll('select')[2].setValue('svg')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(iqTestsAPI.runGroup).toHaveBeenCalledWith(23, {
      model_id: 'model-a', custom_prompt: 'Draw a bicycle', render_mode: 'svg'
    }, expect.any(AbortSignal))
    expect(iqTestsAPI.runAccount).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('#15')
  })
})
