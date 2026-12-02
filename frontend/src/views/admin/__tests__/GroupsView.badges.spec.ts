import { defineComponent } from 'vue'
import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import GroupsView from '../GroupsView.vue'
import type { AdminGroup } from '@/types'

const mocks = vi.hoisted(() => ({
  list: vi.fn(), create: vi.fn(), update: vi.fn(), getAll: vi.fn(), getUsageSummary: vi.fn(),
  getCapacitySummary: vi.fn(), getLiveCapability: vi.fn(), getModelAllowlistCandidates: vi.fn(),
  showSuccess: vi.fn(), showError: vi.fn()
}))
const auth = vi.hoisted(() => ({ isSimpleMode: false }))
vi.mock('@/api/admin', () => ({ adminAPI: {
  groups: mocks, accounts: { list: vi.fn(), getById: vi.fn() }
} }))
vi.mock('@/stores/app', () => ({ useAppStore: () => mocks }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/stores/onboarding', () => ({ useOnboardingStore: () => ({ isCurrentStep: () => false }) }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string) => key })
}))
enableAutoUnmount(afterEach)

const group = {
  id: 42, name: 'Primary', description: null, platform: 'anthropic', rate_multiplier: 1,
  is_exclusive: false, status: 'active', subscription_type: 'standard',
  daily_limit_usd: null, weekly_limit_usd: null, monthly_limit_usd: null,
  image_price_1k: null, image_price_2k: null, image_price_4k: null,
  video_price_480p: null, video_price_720p: null, video_price_1080p: null,
  fallback_group_id: null, fallback_group_id_on_invalid_request: null,
  model_routing: null, model_routing_enabled: false, supported_model_scopes: [], sort_order: 0,
  badges: [{ text: '特惠', text_en: 'Promo', tone: 'warn', is_new: true, expires_at: '2020-01-01T00:00:00Z' }]
} as AdminGroup

function mountView() {
  return mount(GroupsView, { global: { stubs: {
    AppLayout: { template: '<main><slot /></main>' },
    TablePageLayout: { template: '<section><slot name="filters" /><slot name="table" /></section>' },
    DataTable: { props: ['data'], template: '<div><div v-for="row in data" :key="row.id"><slot name="cell-name" :value="row.name" :row="row" /><slot name="cell-actions" :row="row" /></div></div>' },
    BaseDialog: defineComponent({ props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' }),
    ConfirmDialog: true, EmptyState: true, Select: true, Icon: true, PlatformIcon: true,
    Pagination: true, GroupCapacityBadge: true, GroupRateMultipliersModal: true,
    GroupRPMOverridesModal: true, VueDraggable: true
  } } })
}

async function edit(wrapper: VueWrapper) {
  await flushPromises()
  await wrapper.findAll('button').find(button => button.text() === 'common.edit')!.trigger('click')
  await flushPromises()
}

describe('GroupsView badge requests', () => {
  beforeEach(() => {
    localStorage.clear()
    auth.isSimpleMode = false
    Object.values(mocks).forEach(mock => mock.mockReset())
    mocks.list.mockResolvedValue({ items: [group], total: 1, page: 1, page_size: 20, pages: 1 })
    mocks.getAll.mockResolvedValue([])
    mocks.getModelAllowlistCandidates.mockResolvedValue([])
    mocks.getUsageSummary.mockResolvedValue([])
    mocks.getCapacitySummary.mockResolvedValue([])
    mocks.getLiveCapability.mockResolvedValue({ supported: false })
    mocks.create.mockResolvedValue(group)
    mocks.update.mockResolvedValue(group)
  })

  it.each([false, true])('includes complete badges in create payloads (simple mode: %s)', async (simple) => {
    auth.isSimpleMode = simple
    const wrapper = mountView()
    await flushPromises()
    await wrapper.get('[data-tour="groups-create-btn"]').trigger('click')
    await wrapper.get('[data-tour="group-form-name"]').setValue('New group')
    await wrapper.get('[data-badge-preset="new"]').trigger('click')
    await wrapper.get('#create-group-form').trigger('submit')
    await flushPromises()
    expect(mocks.create).toHaveBeenCalledWith(expect.objectContaining({ badges: [expect.objectContaining({
      text: '上新', text_en: 'New', tone: 'accent', is_new: true, expires_at: expect.any(String)
    })] }))
  })

  it.each([false, true])('keeps expired metadata on edit and sends [] when cleared (simple mode: %s)', async (simple) => {
    auth.isSimpleMode = simple
    const wrapper = mountView()
    await edit(wrapper)
    expect(wrapper.text()).toContain('admin.groups.badges.expired')
    await wrapper.get('#edit-group-form').trigger('submit')
    await flushPromises()
    expect(mocks.update).toHaveBeenLastCalledWith(42, expect.objectContaining({ badges: group.badges }))
    await edit(wrapper)
    await wrapper.get('[data-badge-remove]').trigger('click')
    await wrapper.get('#edit-group-form').trigger('submit')
    await flushPromises()
    expect(mocks.update).toHaveBeenLastCalledWith(42, expect.objectContaining({ badges: [] }))
    expect(group.badges).toHaveLength(1)
  })
})
