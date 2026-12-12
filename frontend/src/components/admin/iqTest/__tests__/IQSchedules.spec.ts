import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { adminAPI } from '@/api/admin'
import { iqTestsAPI, type IQPrompt, type IQRun, type IQSchedule } from '@/api/admin/iqTests'
import messages from '@/i18n/locales/en/admin/iqTests'
import IQScheduleEditor from '../IQScheduleEditor.vue'
import IQScheduleList from '../IQScheduleList.vue'
import type { AdminGroup } from '@/types'

vi.mock('@/api/admin', () => ({
  adminAPI: { groups: { getAllIncludingInactive: vi.fn(), getModelAllowlistCandidates: vi.fn() } }
}))
vi.mock('@/api/admin/iqTests', () => ({
  iqTestsAPI: { listSchedules: vi.fn(), saveSchedule: vi.fn(), deleteSchedule: vi.fn(), runSchedule: vi.fn(), getRun: vi.fn(), getSettings: vi.fn(), testNotification: vi.fn() }
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn() }) }))

const group = { id: 7, name: 'Premium', platform: 'openai' } as AdminGroup
const privatePrompt = { id: 2, name: 'Private', enabled: true, allow_public: false } as IQPrompt
const prompts = [
  { id: 1, name: 'Pelican', enabled: true, allow_public: true } as IQPrompt,
  privatePrompt,
  { id: 3, name: 'Disabled', enabled: false, allow_public: true } as IQPrompt
]
const schedule: IQSchedule = {
  id: 19, name: 'Daily sample', group_id: 7, prompt_id: 1, model_id: 'example',
  cron_expression: '0 9 * * *', enabled: true, publish_to_public: true, max_results: 30,
  last_status: 'success', last_run_at: '2026-11-03T09:00:00Z', next_run_at: '2026-11-04T09:00:00Z'
}
const running: IQRun = {
  id: 25, schedule_id: 19, target_type: 'group', group_id: 7, requested_model: 'example',
  status: 'running', is_public: false, started_at: '2026-11-03T10:00:00Z'
}

function global() {
  return {
    plugins: [createI18n({
      legacy: false, locale: 'en',
      messages: { en: { admin: messages, common: {
        actions: 'Actions', all: 'All', cancel: 'Cancel', confirm: 'Confirm', delete: 'Delete',
        edit: 'Edit', loading: 'Loading', save: 'Save'
      } } }
    })],
    stubs: {
      BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' },
      ConfirmDialog: { props: ['show'], template: '<button v-if="show" data-confirm @click="$emit(\'confirm\')">Confirm</button>' }
    }
  }
}

describe('IQ schedule management', () => {
  afterEach(() => vi.useRealTimers())

  beforeEach(() => {
    vi.resetAllMocks()
    vi.mocked(adminAPI.groups.getAllIncludingInactive).mockResolvedValue([group])
    vi.mocked(adminAPI.groups.getModelAllowlistCandidates).mockResolvedValue(['example'])
    vi.mocked(iqTestsAPI.listSchedules).mockResolvedValue([schedule])
    vi.mocked(iqTestsAPI.saveSchedule).mockResolvedValue(schedule)
    vi.mocked(iqTestsAPI.deleteSchedule).mockResolvedValue()
    vi.mocked(iqTestsAPI.runSchedule).mockResolvedValue(running)
    vi.mocked(iqTestsAPI.getRun).mockResolvedValue(running)
  })

  it('prefilters schedules by group and emits the plan ID for record history', async () => {
    const wrapper = mount(IQScheduleList, { props: { prompts, initialGroupId: 7 }, global: global() })
    await flushPromises()
    expect(iqTestsAPI.listSchedules).toHaveBeenCalledWith({ group_id: 7 })
    expect(wrapper.get('tbody').text()).toContain('Daily sample')
    expect(wrapper.get('tbody').text()).toContain('Premium')
    await wrapper.findAll('tbody button')[1].trigger('click')
    expect(wrapper.emitted('history')).toEqual([[19]])
    await wrapper.get('select').setValue('')
    await flushPromises()
    expect(iqTestsAPI.listSchedules).toHaveBeenLastCalledWith(undefined)
  })

  it('toggles and deletes a schedule through the respective APIs', async () => {
    const wrapper = mount(IQScheduleList, { props: { prompts }, global: global() })
    await flushPromises()
    await wrapper.get('[role="switch"]').setValue(false)
    await flushPromises()
    expect(iqTestsAPI.saveSchedule).toHaveBeenCalledWith(expect.objectContaining({ enabled: false }), 19)
    await wrapper.findAll('tbody button')[3].trigger('click')
    await wrapper.get('[data-confirm]').trigger('click')
    await flushPromises()
    expect(iqTestsAPI.deleteSchedule).toHaveBeenCalledTimes(1)
    expect(iqTestsAPI.deleteSchedule).toHaveBeenCalledWith(19)
  })

  it('shows immediate background feedback, polls the run, and links to its schedule history', async () => {
    vi.useFakeTimers()
    vi.mocked(iqTestsAPI.getRun).mockResolvedValueOnce(running).mockResolvedValueOnce({ ...running, status: 'success' })
    const wrapper = mount(IQScheduleList, { props: { prompts }, global: global() })
    await flushPromises()
    const run = wrapper.findAll('tbody button')[0]
    await run.trigger('click')
    await run.trigger('click')
    expect(iqTestsAPI.runSchedule).toHaveBeenCalledTimes(1)
    expect(iqTestsAPI.runSchedule).toHaveBeenCalledWith(19)
    await flushPromises()
    expect(wrapper.get('[role="status"]').text()).toContain('Scheduled check #25 is running in the background.')
    await wrapper.get('[role="status"] button').trigger('click')
    expect(wrapper.emitted('history')).toEqual([[19]])

    await vi.advanceTimersByTimeAsync(4000)
    expect(iqTestsAPI.getRun).toHaveBeenCalledTimes(1)
    expect(iqTestsAPI.getRun).toHaveBeenCalledWith(25, expect.any(AbortSignal))
    expect(wrapper.get('[role="status"]').text()).toContain('running in the background')
    await vi.advanceTimersByTimeAsync(4000)
    expect(wrapper.get('[role="status"]').text()).toContain('Scheduled check #25 finished (Success).')
    await vi.advanceTimersByTimeAsync(4000)
    expect(iqTestsAPI.getRun).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('applies the Cron preset and clears auto-publication when the prompt changes', async () => {
    const wrapper = mount(IQScheduleEditor, { props: { groups: [group], prompts, source: schedule }, global: global() })
    await flushPromises()
    expect(wrapper.get('datalist option').attributes('value')).toBe('example')
    expect(wrapper.findAll('select')[1].text()).not.toContain('Disabled')
    await wrapper.findAll('form button')[2].trigger('click')
    await wrapper.findAll('select')[1].setValue('2')
    const publish = wrapper.findAll<HTMLInputElement>('input[type="checkbox"]')[1]
    expect(publish.element.checked).toBe(false)
    expect(publish.element.disabled).toBe(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(iqTestsAPI.saveSchedule).toHaveBeenCalledWith(expect.objectContaining({
      cron_expression: '0 9,21 * * *', prompt_id: 2, publish_to_public: false
    }), 19)
    expect(wrapper.emitted('saved')).toHaveLength(1)
  })

  it('defaults to no quarantine and enables both notifications with inherited recipients', async () => {
    vi.mocked(iqTestsAPI.getSettings).mockResolvedValue({
      iq_test_smtp_ready: true, iq_test_notify_emails: ['test@example.org'], iq_test_timezone: 'UTC'
    } as Awaited<ReturnType<typeof iqTestsAPI.getSettings>>)
    const wrapper = mount(IQScheduleEditor, { props: { groups: [group], prompts, source: schedule }, global: global() })
    await flushPromises()
    const mode = wrapper.get<HTMLSelectElement>('[name=iq-mode]')
    expect(mode.element.value).toBe('off')
    await mode.setValue('observe')
    expect(wrapper.text()).toContain('A valid answer scoring 0 can count as degraded')
    expect(wrapper.text()).toContain('Leave unchecked to pause it only in this group')
    expect(wrapper.find('[name=iq-notify]').exists()).toBe(false)
    await mode.setValue('auto')
    await flushPromises()
    await wrapper.get('[name=iq-notify]').setValue(true)
    expect(wrapper.text()).toContain('test@example.org')
    await wrapper.get('fieldset button').trigger('click')
    expect(iqTestsAPI.testNotification).toHaveBeenCalledWith(['test@example.org'], 'quarantined')
    await wrapper.get('form').trigger('submit')
    expect(iqTestsAPI.saveSchedule).toHaveBeenCalledWith(expect.objectContaining({
      quarantine: { mode: 'auto', min_available: 1, allow_shared: false, recovery_cron: '*/15 * * * *',
        recovery_passes: 2, notify_quarantined: true, notify_released: true, emails: [] }
    }), schedule.id)
  })

  it('saves independent one-minute checks and five-minute retests unchanged', async () => {
    const wrapper = mount(IQScheduleEditor, { props: { groups: [group], prompts, source: schedule }, global: global() })
    await flushPromises()
    await wrapper.get('[name=iq-mode]').setValue('auto')
    await wrapper.get('[aria-describedby="iq-cron-hint"]').setValue('* * * * *')
    await wrapper.get('fieldset input[type=checkbox]').setValue(true)
    await wrapper.get('fieldset input[maxlength="128"]').setValue('*/5 * * * *')
    await wrapper.get('form').trigger('submit')
    expect(iqTestsAPI.saveSchedule).toHaveBeenCalledWith(expect.objectContaining({
      cron_expression: '* * * * *',
      quarantine: expect.objectContaining({ allow_shared: true, recovery_cron: '*/5 * * * *' })
    }), schedule.id)
  })

  it('uses the default retention and guards a pending create from a second submission', async () => {
    let complete: (item: IQSchedule) => void = () => undefined
    vi.mocked(iqTestsAPI.saveSchedule).mockImplementation(() => new Promise(resolve => { complete = resolve }))
    const wrapper = mount(IQScheduleEditor, { props: { groups: [group], prompts, groupId: 7 }, global: global() })
    await flushPromises()
    await wrapper.findAll('input')[0].setValue('New schedule')
    await wrapper.get('input[list]').setValue('example')
    await wrapper.findAll('select')[1].setValue('1')
    await wrapper.get('form').trigger('submit')
    await wrapper.get('form').trigger('submit')
    expect(iqTestsAPI.saveSchedule).toHaveBeenCalledTimes(1)
    expect(iqTestsAPI.saveSchedule).toHaveBeenCalledWith(expect.objectContaining({
      group_id: 7, max_results: 30, publish_to_public: false
    }), undefined)
    complete(schedule)
    await flushPromises()
    expect(wrapper.emitted('saved')).toHaveLength(1)
  })
})
