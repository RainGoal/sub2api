import { adminAPI } from '@/api'
import { opsAPI, type OpsDashboardOverview, type OpsGroupView, type OpsRealtimeTrafficSummaryResponse } from '@/api/admin/ops'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import OpsDashboardHeader from '../OpsDashboardHeader.vue'
import OpsGroupPicker from '../OpsGroupPicker.vue'

const getAll = vi.hoisted(() => vi.fn())
vi.mock('@/api', () => ({ adminAPI: { groups: { getAll } } }))
vi.mock('@/api/admin/ops', () => ({
  opsAPI: { getRealtimeTrafficSummary: vi.fn().mockResolvedValue({ enabled: true, summary: null }) }
}))
vi.mock('@/stores', () => ({
  useAdminSettingsStore: () => ({ opsRealtimeMonitoringEnabled: true, setOpsRealtimeMonitoringEnabledLocal: vi.fn() })
}))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string) => key })
}))

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(adminAPI.groups.getAll).mockResolvedValue([
    { id: 9, name: 'Secondary', platform: 'openai' },
    { id: 4, name: 'Primary', platform: 'openai' },
    { id: 7, name: 'Claude', platform: 'anthropic' }
  ] as Awaited<ReturnType<typeof adminAPI.groups.getAll>>)
})

const mainView: OpsGroupView = { id: 'production', name: 'Production', platform: 'openai', group_ids: [4, 9] }
const supportView: OpsGroupView = { id: 'support', name: 'Support', group_ids: [7] }

function mountHeader(overrides: Partial<InstanceType<typeof OpsDashboardHeader>['$props']> = {}) {
  return mount(OpsDashboardHeader, {
    props: {
      platform: 'openai', groupIds: [4], timeRange: '1h', queryMode: 'auto', loading: false, lastUpdated: null,
      groupViews: [mainView, supportView], defaultGroupViewId: mainView.id, ...overrides
    },
    global: { stubs: {
      Select: true, HelpTooltip: true, Icon: true,
      BaseDialog: { props: ['show'], template: '<section v-if="show" role="dialog"><slot /><slot name="footer" /></section>' }
    } }
  })
}

describe('OpsDashboardHeader group controls', () => {
  it('scopes the searchable picker to the platform and sends canonical multi-group selections to realtime traffic', async () => {
    const wrapper = mountHeader()
    await flushPromises()
    const picker = wrapper.getComponent(OpsGroupPicker)
    await picker.get('button').trigger('click')
    expect(picker.text()).toContain('Secondary')
    expect(picker.text()).not.toContain('Claude')

    await picker.get('input[type="search"]').setValue('second')
    expect(picker.findAll('input[type="checkbox"]')).toHaveLength(1)
    await picker.findAll('button').find((button) => button.text() === 'admin.ops.groupViews.selectMatches')!.trigger('click')
    expect(wrapper.emitted('update:groupIds')).toEqual([[[4, 9]]])

    await wrapper.setProps({ groupIds: [4, 9] })
    expect(opsAPI.getRealtimeTrafficSummary).toHaveBeenLastCalledWith('1min', 'openai', null, [4, 9])
    await picker.findAll('button').find((button) => button.text() === 'common.clear')!.trigger('click')
    expect(wrapper.emitted('update:groupIds')).toEqual([[[4, 9]], [[]]])

    const platformSelect = wrapper.findAllComponents({ name: 'Select' })[0]
    platformSelect.vm.$emit('update:modelValue', 'anthropic')
    expect(wrapper.emitted('update:platform')).toEqual([['anthropic']])
    expect(wrapper.emitted('update:groupIds')?.at(-1)).toEqual([[]])
  })

  it('activates saved capsules and the unfiltered scope', async () => {
    const wrapper = mountHeader({ groupIds: [4, 9] })
    const capsules = wrapper.get('nav').findAll('button')
    expect(capsules.find((button) => button.text().includes('Production'))!.attributes('aria-pressed')).toBe('true')
    await capsules.find((button) => button.text() === 'Support')!.trigger('click')
    await capsules.find((button) => button.text() === 'common.all')!.trigger('click')
    expect(wrapper.emitted('applyGroupView')).toEqual([[supportView], [null]])
  })

  it('ignores an outdated realtime response that completes after the group scope changes', async () => {
    let resolvePrevious!: (value: OpsRealtimeTrafficSummaryResponse) => void
    let resolveCurrent!: (value: OpsRealtimeTrafficSummaryResponse) => void
    vi.mocked(opsAPI.getRealtimeTrafficSummary)
      .mockImplementationOnce(() => new Promise((resolve) => { resolvePrevious = resolve }))
      .mockImplementationOnce(() => new Promise((resolve) => { resolveCurrent = resolve }))
    const wrapper = mountHeader({ overview: {} as OpsDashboardOverview })
    await wrapper.setProps({ groupIds: [4, 9] })
    const summary = (current: number): OpsRealtimeTrafficSummaryResponse => ({
      enabled: true,
      summary: {
        window: '1min', start_time: '', end_time: '', platform: 'openai',
        qps: { current, peak: current, avg: current }, tps: { current: 0, peak: 0, avg: 0 }
      }
    })
    resolveCurrent(summary(60))
    await flushPromises()
    resolvePrevious(summary(180))
    await flushPromises()
    expect(wrapper.text()).toContain('60.0')
    expect(wrapper.text()).not.toContain('180.0')
  })

  it('creates a view from the selected groups and guards duplicate submissions until the saved state is returned', async () => {
    const wrapper = mountHeader({ groupIds: [4, 9] })
    await flushPromises()
    await wrapper.get('nav').findAll('button').find((button) => button.text() === 'admin.ops.groupViews.saveCurrent')!.trigger('click')
    const dialog = wrapper.get('[role="dialog"]')
    await dialog.get('input[type="text"]').setValue(' Core traffic ')
    expect(dialog.findAll<HTMLInputElement>('input[type="checkbox"]:checked')).toHaveLength(2)
    const save = dialog.findAll('button').find((button) => button.text() === 'common.save')!
    await save.trigger('click')
    await save.trigger('click')
    const submitted = wrapper.emitted('saveGroupViews')
    expect(submitted).toHaveLength(1)
    expect(submitted?.[0][0]).toEqual({
      group_views: [mainView, supportView, { id: expect.any(String), name: 'Core traffic', platform: 'openai', group_ids: [4, 9] }],
      default_group_view_id: mainView.id
    })
    const saved = submitted![0][0] as { group_views: OpsGroupView[] }
    const done = submitted![0][1] as (saved: boolean) => void
    await wrapper.setProps({ savingGroupViews: true })
    done(true)
    await wrapper.setProps({ savingGroupViews: false, groupViews: saved.group_views })
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  })

  it('edits views, removes a former default, sets a new default and keeps the draft available after a failed save', async () => {
    const wrapper = mountHeader()
    await wrapper.get('nav').findAll('button').find((button) => button.text() === 'admin.ops.groupViews.manage')!.trigger('click')
    const dialog = wrapper.get('[role="dialog"]')
    const row = (name: string) => dialog.findAll('li').find((item) => item.text().includes(name))!
    await row('Support').findAll('button').find((button) => button.text() === 'common.edit')!.trigger('click')
    await dialog.get('input[type="text"]').setValue('Support priority')
    await dialog.get('form').trigger('submit')
    await row('Production').findAll('button').find((button) => button.text() === 'common.delete')!.trigger('click')
    await row('Support priority').findAll('button').find((button) => button.text() === 'admin.ops.groupViews.setDefault')!.trigger('click')

    await dialog.findAll('button').find((button) => button.text() === 'common.save')!.trigger('click')
    expect(wrapper.emitted('saveGroupViews')?.map(([patch]) => patch)).toEqual([{
      group_views: [{ ...supportView, name: 'Support priority' }], default_group_view_id: 'support'
    }])
    const done = wrapper.emitted('saveGroupViews')![0][1] as (saved: boolean) => void
    await wrapper.setProps({ savingGroupViews: true })
    done(false)
    await wrapper.setProps({ savingGroupViews: false })
    expect(row('Support priority').exists()).toBe(true)
    await row('Support priority').findAll('button').find((button) => button.text() === 'admin.ops.groupViews.unsetDefault')!.trigger('click')
    await dialog.findAll('button').find((button) => button.text() === 'common.save')!.trigger('click')
    expect(wrapper.emitted('saveGroupViews')?.at(-1)?.[0]).toEqual({
      group_views: [{ ...supportView, name: 'Support priority' }], default_group_view_id: ''
    })
  })
})
