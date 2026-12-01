import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { reactive } from 'vue'

const { listApplications, getConfig, replace, push } = vi.hoisted(() => ({
  listApplications: vi.fn(), getConfig: vi.fn(), replace: vi.fn(), push: vi.fn()
}))
const route = reactive<{ query: Record<string, string> }>({ query: {} })
vi.mock('@/api/admin/invoices', () => ({ adminInvoicesAPI: { listApplications, getConfig } }))
vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => ({ replace, push }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string, params?: Record<string, unknown>) => (params ? `${key} ${JSON.stringify(params)}` : key) })
}))

import AdminInvoicesView from '../AdminInvoicesView.vue'

const stubs = {
  AppLayout: { template: '<div><slot /></div>' },
  TablePageLayout: { template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>' },
  DataTable: {
    props: ['data', 'loading'],
    template: '<div><div v-for="row in data" :key="row.id" class="invoice-row"><slot name="cell-application_no" :row="row" /><slot name="cell-status" :row="row" /><slot name="cell-actions" :row="row" /></div><slot v-if="!data.length" name="empty" /></div>'
  },
  Select: {
    props: ['modelValue', 'options'],
    emits: ['update:modelValue', 'change'],
    template: '<select :value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value); $emit(\'change\', $event.target.value)"><option v-for="o in options" :key="o.value" :value="o.value">{{ o.label }}</option></select>'
  },
  Pagination: true,
  'router-link': { template: '<a><slot /></a>' },
  InvoiceApplicationDialog: {
    props: ['applicationId'],
    emits: ['close'],
    template: '<div><span data-testid="dialog-stub">{{ applicationId }}</span><button data-testid="dialog-close" @click="$emit(\'close\')" /></div>'
  }
}

const row = {
  id: 5, application_no: 'INV20261201ABCDEF', user_id: 11, user_email: 'owner@example.com', invoice_type: 'normal',
  title_type: 'company', title_name: '示例科技有限公司', tax_id: '91310000MA1FL0000X', total_amount_cny: 1212,
  order_count: 2, status: 'pending', created_at: '2026-12-01T08:00:00Z'
}

function listResult(overrides = {}) {
  return { items: [row], total: 1, page: 1, page_size: 20, pages: 1, status_counts: { pending: 3, issued: 8 }, ...overrides }
}

describe('AdminInvoicesView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    route.query = {}
    listApplications.mockResolvedValue(listResult())
    getConfig.mockResolvedValue({ enabled: true, eligible_channels: [] })
  })

  it('shows status counts with a pending badge and filters by tab', async () => {
    const wrapper = mount(AdminInvoicesView, { global: { stubs } })
    await flushPromises()

    expect(wrapper.get('[data-testid="invoice-tab-all"]').text()).toContain('11')
    const pending = wrapper.get('[data-testid="invoice-tab-pending"]')
    expect(pending.find('.bg-red-500').text()).toBe('3')
    expect(wrapper.find('[data-testid="invoice-disabled-banner"]').exists()).toBe(false)

    await pending.trigger('click')
    await flushPromises()
    expect(listApplications).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1, status: 'pending' }))
  })

  it('routes an auto search to the email filter', async () => {
    const wrapper = mount(AdminInvoicesView, { global: { stubs } })
    await flushPromises()
    const search = wrapper.get('[data-testid="invoice-search"]')
    await search.setValue('owner@example.com')
    await search.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(listApplications).toHaveBeenLastCalledWith(expect.objectContaining({ user_email: 'owner@example.com' }))
    expect(listApplications.mock.lastCall![0]).not.toHaveProperty('title_keyword')
    expect(wrapper.get('[data-testid="invoice-search-hint"]').text()).toContain('admin.invoices.search.fields.user_email')
  })

  it('opens the application named in the query and clears it on close', async () => {
    route.query = { application_id: '5', status: 'issued' }
    const wrapper = mount(AdminInvoicesView, { global: { stubs } })
    await flushPromises()
    expect(listApplications).toHaveBeenCalledWith(expect.objectContaining({ status: 'issued' }))
    expect(wrapper.get('[data-testid="dialog-stub"]').text()).toBe('5')

    await wrapper.get('[data-testid="dialog-close"]').trigger('click')
    await flushPromises()
    expect(replace).toHaveBeenCalledWith({ query: { status: 'issued' } })
  })

  it('shows the disabled banner and a permission state', async () => {
    getConfig.mockResolvedValue({ enabled: false, eligible_channels: [] })
    listApplications.mockRejectedValue({ status: 403 })
    const wrapper = mount(AdminInvoicesView, { global: { stubs } })
    await flushPromises()
    expect(wrapper.find('[data-testid="invoice-disabled-banner"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="invoice-empty"]').text()).toContain('admin.invoices.errors.forbidden')
    expect(wrapper.find('.invoice-row').exists()).toBe(false)
  })

  it('opens the processing dialog from a row action', async () => {
    const wrapper = mount(AdminInvoicesView, { global: { stubs } })
    await flushPromises()
    await wrapper.get('[data-testid="invoice-open-5"]').trigger('click')
    expect(wrapper.get('[data-testid="invoice-open-5"]').text()).toBe('admin.invoices.process')
    expect(wrapper.get('[data-testid="dialog-stub"]').text()).toBe('5')
  })
})
