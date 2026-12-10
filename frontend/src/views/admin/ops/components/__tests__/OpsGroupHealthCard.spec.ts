import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { ref } from 'vue'
import type { OpsGroupHealthItem, OpsGroupHealthResponse } from '@/api/admin/ops'
import OpsGroupHealthCard from '../OpsGroupHealthCard.vue'

vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({
    locale: ref('en'),
    t: (key: string, params?: Record<string, unknown>) => params ? `${key}:${Object.values(params).join(',')}` : key
  })
}))

function healthItem(
  groupId: number,
  name: string,
  requests: number,
  errors: number,
  drag: number
): OpsGroupHealthItem {
  return {
    group_id: groupId,
    group_name: name,
    platform: 'openai',
    success_count: requests - errors,
    request_count_total: requests,
    request_count_sla: requests,
    error_count_total: errors,
    error_count_sla: errors,
    business_limited_count: 0,
    sla: 1 - errors / requests,
    error_rate: errors / requests,
    upstream_error_rate: errors / requests,
    upstream_error_count_excl_429_529: errors,
    upstream_429_count: 5,
    upstream_529_count: 3,
    error_share: errors / 32,
    sla_drag: drag
  }
}

const core = healthItem(1, 'Core', 400, 30, 0.01)
const relay = healthItem(2, 'Relay', 10, 1, 0.02)
const stable = {
  ...healthItem(3, 'Stable', 200, 0, -0.015),
  request_count_total: 450,
  error_count_total: 250,
  business_limited_count: 250
}
const sandbox = healthItem(4, 'Sandbox', 2, 1, 0.03)
const health: OpsGroupHealthResponse = {
  start_time: '2026-12-11T10:00:00Z',
  end_time: '2026-12-11T11:00:00Z',
  platform: 'openai',
  total_success_count: 580,
  total_error_count_sla: 32,
  total_request_count_sla: 612,
  overall_sla: 580 / 612,
  items: [core, relay, stable, sandbox]
}

function mountCard(props: Partial<InstanceType<typeof OpsGroupHealthCard>['$props']> = {}) {
  return mount(OpsGroupHealthCard, {
    props: { health, loading: false, error: false, slaThreshold: 90, pinnedGroupIds: [3], pinSaving: false, ...props },
    global: { stubs: { HelpTooltip: true } }
  })
}

function groups(wrapper: ReturnType<typeof mountCard>) {
  return wrapper.findAll('[data-testid="health-focus"]').map((button) => button.text())
}

describe('OpsGroupHealthCard', () => {
  it('sorts by drag first and supports changing how the groups are ranked', async () => {
    const wrapper = mountCard()
    expect(groups(wrapper)).toEqual(['Relay', 'Core', 'Stable'])
    const sort = wrapper.get('[data-testid="health-sort"]')
    for (const [value, order] of [
      ['errors', ['Core', 'Relay', 'Stable']],
      ['requests', ['Stable', 'Core', 'Relay']],
      ['pinned', ['Stable', 'Relay', 'Core']],
      ['sla', ['Relay', 'Core', 'Stable']]
    ] as const) {
      await sort.setValue(value)
      expect(groups(wrapper)).toEqual(order)
    }
  })

  it('hides small samples by default and combines abnormal, watched and search filters', async () => {
    const wrapper = mountCard({ pinnedGroupIds: [2, 3] })
    expect(wrapper.get('[data-testid="health-hidden-count"]').text()).toContain(':1')
    await wrapper.get('[data-testid="health-only-abnormal"]').setValue(true)
    expect(groups(wrapper)).toEqual(['Relay', 'Core'])
    await wrapper.get('[data-testid="health-only-pinned"]').setValue(true)
    expect(groups(wrapper)).toEqual(['Relay'])
    await wrapper.get('[data-testid="health-search"]').setValue(' CoRe ')
    expect(groups(wrapper)).toEqual([])
    await wrapper.get('[data-testid="health-only-pinned"]').setValue(false)
    expect(groups(wrapper)).toEqual(['Core'])
    await wrapper.get('[data-testid="health-search"]').setValue('')
    await wrapper.get('[data-testid="health-min-requests"]').setValue('0')
    expect(groups(wrapper)).toEqual(['Sandbox', 'Relay', 'Core'])
    expect(wrapper.find('[data-testid="health-hidden-count"]').exists()).toBe(false)
  })

  it('uses the configured SLA threshold and warning buffer', () => {
    const wrapper = mountCard({ slaThreshold: 92.48 })
    const [relayRow, coreRow, stableRow] = wrapper.findAll('[data-testid="health-row"]')
    expect(relayRow.get('[data-testid="health-sla"]').classes()).toContain('text-red-600')
    expect(coreRow.get('[data-testid="health-sla"]').classes()).toContain('text-yellow-600')
    expect(stableRow.get('[data-testid="health-sla"]').classes()).toContain('text-green-600')
    expect(relayRow.text()).toContain('admin.ops.groupHealth.percentagePoints:+2.00')
    expect(stableRow.text()).toContain('admin.ops.groupHealth.percentagePoints:-1.50')
  })

  it('passes the selected group to both drill-down actions and disables watch mutations while saving', async () => {
    const wrapper = mountCard({ pinnedGroupIds: [2] })
    const firstRow = wrapper.get('[data-testid="health-row"]')
    await firstRow.get('[data-testid="health-focus"]').trigger('click')
    await firstRow.get('[data-testid="health-errors"]').trigger('click')
    const pin = firstRow.get('[data-testid="health-pin"]')
    expect(pin.attributes('aria-pressed')).toBe('true')
    await pin.trigger('click')
    expect(wrapper.emitted('focus')).toEqual([[relay]])
    expect(wrapper.emitted('errors')).toEqual([[relay]])
    expect(wrapper.emitted('toggle-pin')).toEqual([[relay.group_id]])
    await wrapper.setProps({ pinSaving: true })
    expect(pin.attributes('disabled')).toBeDefined()
  })

  it('renders loading, empty and recoverable error states', async () => {
    const wrapper = mountCard({ health: null, loading: true })
    expect(wrapper.get('[role="status"]').text()).toContain('common.loading')
    await wrapper.setProps({ health: { ...health, items: [] }, loading: false })
    expect(wrapper.get('[role="status"]').text()).toContain('admin.ops.groupHealth.empty')
    await wrapper.setProps({ error: true })
    await wrapper.get('[role="alert"] button').trigger('click')
    expect(wrapper.emitted('retry')).toEqual([[]])
  })
})
