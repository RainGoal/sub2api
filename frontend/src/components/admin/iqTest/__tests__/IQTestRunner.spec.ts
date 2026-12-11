import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import IQTestRunner from '../IQTestRunner.vue'
import GroupIQTestModal from '../GroupIQTestModal.vue'
import { iqTestsAPI, type IQPrompt, type IQRun } from '@/api/admin/iqTests'
import { adminAPI } from '@/api/admin'
import messages from '@/i18n/locales/en/admin/iqTests'
import type { AccountListItem, AdminGroup } from '@/types'

vi.mock('@/api/admin', () => ({
  adminAPI: { accounts: { getAvailableModels: vi.fn(), list: vi.fn() }, groups: { getModelAllowlistCandidates: vi.fn() } }
}))
vi.mock('@/api/admin/iqTests', async importOriginal => ({
  ...await importOriginal<typeof import('@/api/admin/iqTests')>(),
  iqTestsAPI: {
    getSettings: vi.fn(),
    listPrompts: vi.fn(),
    listRuns: vi.fn(),
    runAccount: vi.fn(),
    runGroup: vi.fn(),
    runGroupBatch: vi.fn(),
    getBatchRuns: vi.fn()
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

function groupModal() {
  return mount(GroupIQTestModal, {
    props: { show: true, group: { id: 23, name: 'Test group' } as AdminGroup },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: { admin: messages, common: { loading: 'Loading' } } } })],
      stubs: {
        BaseDialog: { template: '<div><slot /></div>' },
        RouterLink: { props: ['to'], template: '<a :data-to="JSON.stringify(to)"><slot /></a>' }
      }
    }
  })
}

describe('IQ test runner', () => {
  afterEach(() => vi.useRealTimers())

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
    await wrapper.get('select[name="reasoning_effort"]').setValue('high')
    await wrapper.get('form').trigger('submit')
    await wrapper.get('form').trigger('submit')
    expect(iqTestsAPI.runAccount).toHaveBeenCalledTimes(1)
    expect(iqTestsAPI.runAccount).toHaveBeenCalledWith(23, {
      model_id: 'model-a', custom_prompt: 'Summarize this text', render_mode: 'text', reasoning_effort: 'high'
    }, expect.any(Function), expect.any(AbortSignal))
    expect(wrapper.get<HTMLSelectElement>('select[name="reasoning_effort"]').element.disabled).toBe(true)
    expect(wrapper.get('pre').text()).toBe('<script>chunk</script>')
    expect(wrapper.find('script').exists()).toBe(false)
    complete({ ...result, prompt_snapshot: { reasoning_effort: 'high' } })
    await flushPromises()
    expect(wrapper.text()).toContain('#15')
    expect(wrapper.text()).toContain('Final output')
    expect(wrapper.text()).toContain('Reasoning effort: High')
    expect(iqTestsAPI.listRuns).toHaveBeenCalledTimes(2)
  })

  it('streams group output, resets the failed attempt and sends temporary run options', async () => {
    const prompt: IQPrompt = {
      id: 31, is_builtin: true, name: 'Draw a bicycle', description: '', category: 'svg', render_mode: 'svg',
      system_prompt: '', user_prompt: 'Draw a bicycle', max_tokens: 8192, reasoning_effort: 'low',
      timeout_seconds: 120, validation_rules: {}, allow_public: false, enabled: true, sort_order: 0,
      judge_enabled: false, judge_rubric: '', pass_score: 60, excellent_score: 85
    }
    vi.mocked(iqTestsAPI.listPrompts).mockResolvedValue([prompt])
    const finalRun = { ...result, target_type: 'group', group_id: 23 } as const
    let emitEvent: Parameters<typeof iqTestsAPI.runGroup>[2] = () => undefined
    let complete: (run: IQRun) => void = () => undefined
    vi.mocked(iqTestsAPI.runGroup).mockImplementation((_id, _request, onEvent) => {
      emitEvent = onEvent
      emitEvent({ type: 'start', run_id: result.id })
      emitEvent({ type: 'thinking', text: 'Old thinking' })
      emitEvent({ type: 'content', text: 'Old content' })
      return new Promise(resolve => { complete = resolve })
    })
    const wrapper = runner('group')
    await flushPromises()
    const effort = wrapper.get<HTMLSelectElement>('select[name="reasoning_effort"]')
    expect(effort.element.value).toBe('')
    expect(Array.from(effort.element.options, option => option.value)).toEqual(['', 'low', 'medium', 'high', 'xhigh', 'max', 'ultra'])
    await effort.setValue('ultra')
    await wrapper.get('input[name="max_tokens"]').setValue(16384)
    await wrapper.get('input[name="timeout_seconds"]').setValue(600)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(iqTestsAPI.runGroup).toHaveBeenNthCalledWith(1, 23, {
      model_id: 'model-a', prompt_id: 31, reasoning_effort: 'ultra', max_tokens: 16384, timeout_seconds: 600
    }, expect.any(Function), expect.any(AbortSignal))
    expect(iqTestsAPI.runAccount).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('Run #15 is running in the background')
    expect(wrapper.text()).toContain('Old content')
    expect(wrapper.text()).toContain('Old thinking')
    emitEvent({ type: 'retry', run_id: result.id })
    await flushPromises()
    expect(wrapper.text()).toContain('Switching to a backup account to retry')
    expect(wrapper.text()).not.toContain('Old content')
    expect(wrapper.text()).not.toContain('Old thinking')
    emitEvent({ type: 'content', text: 'New content' })
    await flushPromises()
    expect(wrapper.text()).toContain('New content')
    complete(finalRun)
    await flushPromises()
    expect(wrapper.text()).toContain('#15')
    expect(wrapper.text()).toContain('Final output')

    vi.mocked(iqTestsAPI.runGroup).mockResolvedValue({ ...result, target_type: 'group', prompt_snapshot: { reasoning_effort: 'low' } })
    await effort.setValue('')
    await wrapper.get('input[name="max_tokens"]').setValue('')
    await wrapper.get('input[name="timeout_seconds"]').setValue('')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(iqTestsAPI.runGroup).toHaveBeenNthCalledWith(2, 23, { model_id: 'model-a', prompt_id: 31 }, expect.any(Function), expect.any(AbortSignal))
    expect(wrapper.text()).toContain('Reasoning effort: Low')
  })

  it('polls a top-N batch and shows results as each account completes', async () => {
    vi.useFakeTimers()
    const runs = [
      { ...result, account_id: 101, prompt_snapshot: { reasoning_effort: 'max' } },
      { ...result, id: 16, account_id: 102, status: 'failed' as const, error_message: 'Upstream timeout', response_text: '' }
    ]
    let resolveBatch: (value: { batch_id: string; runs: IQRun[] }) => void = () => undefined
    const pendingRuns = runs.map(run => ({ ...run, status: 'running' as const, response_text: undefined, error_message: undefined }))
    vi.mocked(iqTestsAPI.runGroupBatch).mockImplementation(() => new Promise(resolve => { resolveBatch = resolve }))
    vi.mocked(iqTestsAPI.getBatchRuns)
      .mockResolvedValueOnce([runs[0], pendingRuns[1]])
      .mockResolvedValueOnce(runs)
    const wrapper = groupModal()
    await flushPromises()
    await wrapper.get('button[aria-pressed="false"]').trigger('click')
    await wrapper.get('textarea').setValue('Solve this exercise')
    await wrapper.get('select[name="reasoning_effort"]').setValue('max')
    await wrapper.findAll('fieldset select')[1].setValue('2')
    await wrapper.get('form').trigger('submit')
    await wrapper.get('form').trigger('submit')
    expect(iqTestsAPI.runGroupBatch).toHaveBeenCalledTimes(1)
    expect(iqTestsAPI.runGroupBatch).toHaveBeenCalledWith(23, {
      model_id: 'model-a', custom_prompt: 'Solve this exercise', render_mode: 'text', reasoning_effort: 'max', top_n: 2
    }, expect.any(AbortSignal))
    expect(iqTestsAPI.runGroup).not.toHaveBeenCalled()
    resolveBatch({ batch_id: 'example', runs: pendingRuns })
    await flushPromises()
    expect(wrapper.text()).toContain('Batch example is running in the background')
    expect(wrapper.findAll('article p[role="status"]').map(row => row.text())).toEqual(['Running', 'Running'])
    expect(iqTestsAPI.getBatchRuns).not.toHaveBeenCalled()

    await vi.advanceTimersByTimeAsync(2500)
    let articles = wrapper.findAll('article')
    expect(articles[0].text()).toContain('Account #101')
    expect(articles[0].text()).toContain('Final output')
    expect(articles[0].text()).toContain('Reasoning effort: Maximum')
    expect(articles[1].text()).toContain('Account #102')
    expect(articles[1].text()).toContain('Running')

    await vi.advanceTimersByTimeAsync(2500)
    articles = wrapper.findAll('article')
    expect(articles[1].text()).toContain('Upstream timeout')
    expect(articles[1].text()).not.toContain('Reasoning effort')
    expect(wrapper.text()).not.toContain('Batch example is running in the background')
    await vi.advanceTimersByTimeAsync(5000)
    expect(iqTestsAPI.getBatchRuns).toHaveBeenCalledTimes(2)
    expect(iqTestsAPI.getBatchRuns).toHaveBeenCalledWith('example', expect.any(AbortSignal))
    expect(JSON.parse(wrapper.get('a[data-to]').attributes('data-to')!)).toEqual({
      name: 'AdminIQTests', query: { tab: 'schedules', group_id: '23' }
    })
    wrapper.unmount()
  })

  it('stops polling and ignores a late batch update when the dialog closes', async () => {
    vi.useFakeTimers()
    let completePoll: (runs: IQRun[]) => void = () => undefined
    vi.mocked(iqTestsAPI.runGroupBatch).mockResolvedValue({
      batch_id: 'detached',
      runs: [{ ...result, status: 'running', response_text: undefined }]
    })
    vi.mocked(iqTestsAPI.getBatchRuns).mockImplementation(() => new Promise(resolve => { completePoll = resolve }))
    const wrapper = groupModal()
    await flushPromises()
    await wrapper.get('button[aria-pressed="false"]').trigger('click')
    await wrapper.get('textarea').setValue('Solve this exercise')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.text()).toContain('Batch detached is running in the background')
    expect(wrapper.text()).toContain('You can close this window')

    await vi.advanceTimersByTimeAsync(2500)
    const signal = vi.mocked(iqTestsAPI.getBatchRuns).mock.calls[0][1]
    await wrapper.setProps({ show: false })
    expect(signal?.aborted).toBe(true)
    completePoll([result])
    await vi.advanceTimersByTimeAsync(7500)
    expect(iqTestsAPI.getBatchRuns).toHaveBeenCalledTimes(1)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('Final output')
    wrapper.unmount()
  })

  it('bounds manual selection to two through six accounts from the selected group', async () => {
    const accounts = Array.from({ length: 7 }, (_, index) => ({ id: index + 1, name: 'Account ' + (index + 1) } as AccountListItem))
    vi.mocked(adminAPI.accounts.list).mockResolvedValue({ items: accounts, total: accounts.length, page: 1, page_size: 30, pages: 1 })
    vi.mocked(iqTestsAPI.runGroupBatch).mockResolvedValue({ batch_id: 'manual', runs: [{ ...result, account_id: 1 }] })
    const wrapper = groupModal()
    await flushPromises()
    await wrapper.get('button[aria-pressed="false"]').trigger('click')
    await wrapper.get('textarea').setValue('Solve this exercise')
    await wrapper.get('fieldset select').setValue('manual')
    await flushPromises()
    expect(adminAPI.accounts.list).toHaveBeenCalledWith(1, 30, {
      group: '23', lite: '1', sort_by: 'id', sort_order: 'asc'
    }, { signal: expect.any(AbortSignal) })
    const boxes = wrapper.findAll<HTMLInputElement>('input[type="checkbox"]')
    await boxes[0].setValue(true)
    expect(wrapper.get<HTMLButtonElement>('button[type="submit"]').element.disabled).toBe(true)
    for (const checkbox of boxes.slice(1, 6)) await checkbox.setValue(true)
    expect(boxes[6].element.disabled).toBe(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(iqTestsAPI.runGroupBatch).toHaveBeenCalledWith(23,
      expect.objectContaining({ account_ids: [1, 2, 3, 4, 5, 6] }), expect.any(AbortSignal))
    expect(wrapper.get('article h5').text()).toBe('Account 1')
  })
})
