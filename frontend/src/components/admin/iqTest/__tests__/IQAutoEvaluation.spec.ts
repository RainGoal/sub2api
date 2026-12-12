import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { iqTestsAPI, type IQPrompt, type IQRun } from '@/api/admin/iqTests'
import messages from '@/i18n/locales/en/admin/iqTests'
import IQPromptEditor from '../IQPromptEditor.vue'
import IQRunResult from '../IQRunResult.vue'

vi.mock('@/api/admin/iqTests', async importOriginal => ({
  ...await importOriginal<typeof import('@/api/admin/iqTests')>(),
  iqTestsAPI: { savePrompt: vi.fn(), rejudgeRun: vi.fn(), getRun: vi.fn() }
}))

const global = {
  plugins: [createI18n({
    legacy: false, locale: 'en',
    messages: { en: { admin: messages, common: { name: 'Name', save: 'Save', cancel: 'Cancel' } } }
  })],
  stubs: {
    BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' },
    IQResultPreview: true
  }
}

const source: IQPrompt = {
  id: 8, name: 'HTML test', description: '', category: 'custom', render_mode: 'html',
  system_prompt: '', user_prompt: 'Create a page', max_tokens: 4096, timeout_seconds: 120,
  validation_rules: { required_keys: ['report'], preserved_legacy_key: true },
  judge_enabled: false, judge_rubric: '', pass_score: 0, excellent_score: 85,
  allow_public: false, enabled: true, sort_order: 0, is_builtin: false
}

const result: IQRun = {
  id: 42, target_type: 'group', requested_model: 'example', status: 'success', is_public: false,
  started_at: '2026-01-02T00:00:00Z', judge_status: 'skipped', rule_score: 70, auto_score: 70, format_valid: true,
  rule_details: [{ rule: 'required_keys', passed: false, detail: 'Missing key: report' }]
}

describe('IQ automatic evaluation', () => {
  beforeEach(() => vi.resetAllMocks())
  afterEach(() => {
    vi.restoreAllMocks()
    vi.useRealTimers()
  })

  it('persists visual rules, typed JSON values, artifact checks and judge thresholds', async () => {
    vi.mocked(iqTestsAPI.savePrompt).mockResolvedValue(source)
    const wrapper = mount(IQPromptEditor, { props: { source }, global })
    const label = (text: string) => wrapper.findAll('label').find(node => node.text().startsWith(text))!
    expect(label('Passing score').get<HTMLInputElement>('input').element.value).toBe('0')

    await label('Match exact text').get('input').setValue(true)
    await wrapper.get('textarea[aria-label="Match exact text"]').setValue('exact')
    await label('Require all keywords').get('textarea').setValue('one\n\ntwo')
    await label('Require any keyword').get('textarea').setValue('three\nfour')
    await label('Forbidden keywords').get('textarea').setValue('blocked')
    await label('Regular expression').get('input').setValue('^abc')
    await label('Minimum output characters').get('input').setValue(20)
    await wrapper.findAll('button').find(button => button.text() === 'Add field')!.trigger('click')
    await wrapper.get('[aria-label="JSON field path"]').setValue('check.sum')
    await wrapper.get('[aria-label="Expected JSON value"]').setValue('30')
    await label('Minimum SVG primitives').get('input').setValue(15)
    await label('Minimum artifact size').get('input').setValue(100)
    await label('Require SVG viewBox').get('input').setValue(true)
    await label('Require animation').get('input').setValue(true)
    await label('Automatically judge').get('input').setValue(true)
    await label('Scoring rubric').get('textarea').setValue('Four criteria')
    await label('Excellent score').get('input').setValue(94.5)
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(iqTestsAPI.savePrompt).toHaveBeenCalledWith(expect.objectContaining({
      validation_rules: {
        preserved_legacy_key: true, required_keys: ['report'], exact_text: 'exact',
        must_contain_all: ['one', 'two'], must_contain_any: ['three', 'four'], must_not_contain: ['blocked'],
        regex_match: '^abc', min_output_chars: 20, expected_json_fields: { 'check.sum': 30 },
        min_svg_primitives: 15, min_artifact_bytes: 100, require_viewbox: true, require_animation: true
      },
      judge_enabled: true, judge_rubric: 'Four criteria', pass_score: 0, excellent_score: 94.5
    }), 8)
    expect(wrapper.emitted('saved')).toHaveLength(1)
    wrapper.unmount()
  })

  it('requires explicit consent per public detail and starts copies private', async () => {
    vi.mocked(iqTestsAPI.savePrompt).mockResolvedValue(source)
    const shared = { ...source, allow_public: true, public_show_prompt: true, public_show_artifact: true }
    const wrapper = mount(IQPromptEditor, { props: { source: shared, copy: true }, global })
    const check = (name: string) => wrapper.get<HTMLInputElement>(`input[name="${name}"]`)
    expect(check('allow_public').element.checked).toBe(false)
    expect(wrapper.find('input[name="public_show_response"]').exists()).toBe(false)
    await check('allow_public').setValue(true)
    for (const name of ['prompt', 'response', 'artifact', 'explanation']) {
      expect(check('public_show_' + name).element.checked).toBe(false)
    }
    await check('public_show_response').setValue(true)
    await check('public_show_explanation').setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(iqTestsAPI.savePrompt).toHaveBeenCalledWith(expect.objectContaining({
      allow_public: true, public_show_response: true, public_show_explanation: true,
      public_show_prompt: false, public_show_artifact: false
    }), undefined)
    wrapper.unmount()
  })

  it('loads previous consent and clears optional fields when sharing is disabled', async () => {
    vi.mocked(iqTestsAPI.savePrompt).mockResolvedValue(source)
    const shared = { ...source, allow_public: true, public_show_prompt: true, public_show_artifact: true }
    const wrapper = mount(IQPromptEditor, { props: { source: shared }, global })
    expect(wrapper.get<HTMLInputElement>('input[name="public_show_artifact"]').element.checked).toBe(true)
    expect(wrapper.get<HTMLInputElement>('input[name="public_show_response"]').element.checked).toBe(false)
    await wrapper.get('input[name="allow_public"]').setValue(false)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(iqTestsAPI.savePrompt).toHaveBeenCalledWith(expect.objectContaining({
      allow_public: false, public_show_response: false, public_show_explanation: false,
      public_show_prompt: false, public_show_artifact: false
    }), source.id)
    wrapper.unmount()
  })

  it('rejects unquoted JSON strings and keeps artifact controls out of text prompts', async () => {
    const wrapper = mount(IQPromptEditor, { props: { source: { ...source, render_mode: 'text' } }, global })
    expect(wrapper.text()).not.toContain('Require animation')
    await wrapper.findAll('button').find(button => button.text() === 'Add field')!.trigger('click')
    await wrapper.get('[aria-label="JSON field path"]').setValue('code')
    await wrapper.get('[aria-label="Expected JSON value"]').setValue('042')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.get('[role="alert"]').text()).toContain('valid JSON values')
    expect(iqTestsAPI.savePrompt).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('submits once, shows L1 immediately, and polls AI scoring through completion', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    let resolve: (run: IQRun) => void = () => undefined
    vi.mocked(iqTestsAPI.rejudgeRun).mockImplementation(() => new Promise(done => { resolve = done }))
    vi.mocked(iqTestsAPI.getRun)
      .mockResolvedValueOnce({ ...result, judge_status: 'running' })
      .mockResolvedValueOnce({
        ...result, judge_status: 'completed', judge_score: 90, auto_score: 84, auto_verdict: 'normal',
        judge_model: 'judge-model', judge_dimensions: { Accuracy: 90 }, judge_summary: 'Clear answer',
        baseline_score: 79, baseline_delta: 5, admin_verdict: 'excellent'
      })
    const wrapper = mount(IQRunResult, { props: { run: result }, global })
    expect(wrapper.get('details').text()).toContain('Missing key: report')
    const rejudge = wrapper.get<HTMLButtonElement>('button')
    await rejudge.trigger('click')
    await rejudge.trigger('click')
    expect(rejudge.element.disabled).toBe(true)
    expect(iqTestsAPI.rejudgeRun).toHaveBeenCalledTimes(1)
    expect(iqTestsAPI.rejudgeRun).toHaveBeenCalledWith(42)
    resolve({ ...result, judge_status: 'pending' })
    await flushPromises()
    expect(wrapper.text()).toContain('Queued')
    expect(rejudge.element.disabled).toBe(true)

    await vi.advanceTimersByTimeAsync(4000)
    expect(wrapper.text()).toContain('Scoring')
    await vi.advanceTimersByTimeAsync(4000)
    expect(wrapper.text()).toContain('Judge score: 90')
    expect(wrapper.text()).toContain('Accuracy · 90')
    expect(wrapper.text()).toContain('Clear answer')
    expect(wrapper.text()).toContain('Baseline difference: +5')
    expect(wrapper.text()).toContain('Manual verdict: Excellent')
    expect(rejudge.element.disabled).toBe(false)
    await vi.advanceTimersByTimeAsync(8000)
    expect(iqTestsAPI.getRun).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('recovers a concurrent rejudge and shows failure without removing L1 results', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    vi.mocked(iqTestsAPI.rejudgeRun).mockRejectedValue({ status: 409 })
    vi.mocked(iqTestsAPI.getRun)
      .mockResolvedValueOnce({ ...result, judge_status: 'pending' })
      .mockResolvedValueOnce({ ...result, judge_status: 'failed', judge_error: 'The judge timed out' })
    const wrapper = mount(IQRunResult, { props: { run: result }, global })
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('Queued')
    await vi.advanceTimersByTimeAsync(4000)
    expect(wrapper.text()).toContain('Scoring failed')
    expect(wrapper.text()).toContain('The judge timed out')
    expect(wrapper.text()).toContain('L1 rule scoring · 70')
    wrapper.unmount()
  })
})
