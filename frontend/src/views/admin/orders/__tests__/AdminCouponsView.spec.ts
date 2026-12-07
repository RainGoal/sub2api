import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import type { AdminCouponTemplate } from '@/api/admin/coupons'
import coupons from '@/i18n/locales/en/admin/coupons'
import common from '@/i18n/locales/en/common'
import AdminCouponsView from '../AdminCouponsView.vue'

const { get, deleteRequest, showSuccess, showError } = vi.hoisted(() => ({
  get: vi.fn(),
  deleteRequest: vi.fn(),
  showSuccess: vi.fn(),
  showError: vi.fn(),
}))

vi.mock('@/api/client', () => ({ apiClient: { get, delete: deleteRequest } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess, showError }) }))

const base = '/admin/payment/coupons'
const template: AdminCouponTemplate = {
  id: 5,
  code: 'LOYALTY',
  name: 'Loyalty coupon',
  description: '',
  scope: 'all',
  plan_ids: null,
  plan_names: [],
  discount_type: 'percent',
  discount_value: 20,
  max_discount_amount: null,
  min_order_amount: 0,
  currency: 'CNY',
  stack_with_recharge_bonus: false,
  stack_with_invoice: true,
  validity_type: 'relative_days',
  valid_from: null,
  valid_until: null,
  valid_days: 15,
  max_per_user: 2,
  status: 'disabled',
  issued_count: 0,
  available_count: 0,
  locked_count: 0,
  used_count: 0,
  revoked_count: 0,
  total_discount_by_currency: {},
  created_by: 1,
  created_at: '2026-12-07T12:00:00Z',
  updated_at: '2026-12-07T12:00:00Z',
}

function couponPage(items: AdminCouponTemplate[], issuedCount: number) {
  return {
    data: {
      items, page: 1, total: items.length, page_size: 20, pages: 1,
      summary: {
        active_template_count: 0, issued_count: issuedCount,
        available_count: 0, locked_count: 0, used_count: 0,
        revoked_count: 0, total_discount_by_currency: {},
      },
    },
  }
}

function renderView() {
  return mount(AdminCouponsView, {
    global: {
      plugins: [createI18n({
        legacy: false,
        locale: 'en',
        messages: { en: { ...common, admin: coupons } },
      })],
      stubs: {
        AppLayout: { template: '<main><slot /></main>' },
        TablePageLayout: { template: '<div><slot name="filters" /><slot name="table" /></div>' },
        DataTable: {
          props: ['data'],
          template: '<div><div v-for="row in data" :key="row.id"><slot name="cell-actions" :row="row" /></div></div>',
        },
        CouponTemplateDialog: true,
        CouponIssueDialog: true,
        CouponRecordsDrawer: true,
        Icon: true,
        Select: true,
        Teleport: true,
      },
    },
  })
}

const wrappers: Array<ReturnType<typeof renderView>> = []

async function openDelete(overrides: Partial<AdminCouponTemplate> = {}) {
  get.mockResolvedValueOnce(couponPage([template], 37))
  get.mockResolvedValueOnce({ data: { ...template, ...overrides } })
  get.mockResolvedValue(couponPage([], 0))
  const wrapper = renderView()
  wrappers.push(wrapper)
  await flushPromises()
  const action = wrapper.findAll('button').find(button => button.text() === 'Delete')!
  await action.trigger('click')
  await flushPromises()
  expect(get).toHaveBeenNthCalledWith(2, `${base}/${template.id}`)
  const dialog = () => wrapper.get('[role="dialog"]')
  const confirm = () => dialog().get<HTMLButtonElement>('button.btn-danger')
  return { wrapper, dialog, confirm }
}

describe('AdminCouponsView template deletion', () => {
  beforeEach(() => {
    vi.resetAllMocks()
  })

  afterEach(() => {
    wrappers.splice(0).forEach(wrapper => wrapper.unmount())
  })

  it('confirms permanent deletion, sends an empty request and reloads the list and summary', async () => {
    deleteRequest.mockResolvedValue({ data: { id: template.id, mode: 'hard', revoked_count: 0 } })
    const { wrapper, dialog, confirm } = await openDelete()

    expect(dialog().text()).toContain(template.name)
    expect(dialog().text()).toContain('Disabled')
    expect(dialog().text()).toContain('frees up the template code')
    expect(dialog().find('input[type="checkbox"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('37')
    expect(deleteRequest).not.toHaveBeenCalled()
    await confirm().trigger('click')
    await flushPromises()

    expect(deleteRequest).toHaveBeenCalledWith(`${base}/${template.id}`, { data: undefined })
    expect(get).toHaveBeenNthCalledWith(3, base, expect.objectContaining({ signal: expect.any(AbortSignal) }))
    expect(showSuccess).toHaveBeenCalledWith('Coupon template deleted.')
    expect(wrapper.text()).not.toContain('37')
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  })

  it('blocks deletion while any pending order is holding a coupon', async () => {
    const { dialog, confirm } = await openDelete({ locked_count: 2, available_count: 1 })

    expect(dialog().get('[role="alert"]').text()).toContain('2 pending order(s)')
    expect(dialog().get<HTMLInputElement>('input[type="checkbox"]').element.disabled).toBe(true)
    expect(confirm().element.disabled).toBe(true)
    await confirm().trigger('click')
    expect(deleteRequest).not.toHaveBeenCalled()
  })

  it.each([
    { used_count: 1, has_order_history: false },
    { used_count: 0, has_order_history: true },
  ])('explains archiving when redemptions or order history exist (%j)', async (history) => {
    deleteRequest.mockResolvedValue({ data: { id: template.id, mode: 'soft', revoked_count: 0 } })
    const { dialog, confirm } = await openDelete(history)

    expect(dialog().text()).toContain('Order history, coupon records, and issue batch audit data will be kept')
    await confirm().trigger('click')
    await flushPromises()
    expect(showSuccess).toHaveBeenCalledWith('Coupon template archived.')
  })

  it('requires explicit opt-in for unexpired coupons and submits the optional reason once', async () => {
    let finishDelete!: (value: unknown) => void
    deleteRequest.mockReturnValue(new Promise(resolve => { finishDelete = resolve }))
    const { dialog, confirm } = await openDelete({ available_count: 0, unexpired_available_count: 3 })

    expect(dialog().text()).toContain('remaining 3 unused coupon(s)')
    expect(dialog().text()).toContain('select the option above')
    expect(dialog().find('textarea').exists()).toBe(false)
    expect(confirm().element.disabled).toBe(true)
    await dialog().get('input[type="checkbox"]').setValue(true)
    await dialog().get('textarea').setValue('  Coupon campaign ended  ')
    expect(confirm().element.disabled).toBe(false)
    await confirm().trigger('click')
    expect(confirm().element.disabled).toBe(true)
    await confirm().trigger('click')

    expect(deleteRequest).toHaveBeenCalledTimes(1)
    expect(deleteRequest).toHaveBeenCalledWith(`${base}/${template.id}`, {
      data: { revoke_available: true, reason: 'Coupon campaign ended' },
    })
    finishDelete({ data: { id: template.id, mode: 'hard', revoked_count: 3 } })
    await flushPromises()
    expect(showSuccess).toHaveBeenCalledWith('Coupon template removed from the list and 3 unused coupon(s) revoked.')
  })

  it('updates the confirmation when new coupons are issued or locked after opening it', async () => {
    deleteRequest.mockRejectedValueOnce({
      status: 409, reason: 'COUPON_TEMPLATE_HAS_AVAILABLE_COUPONS', metadata: { available_count: '4' },
    }).mockRejectedValueOnce({
      status: 409, reason: 'COUPON_TEMPLATE_HAS_LOCKED_COUPONS', metadata: { locked_count: '2' },
    })
    const { dialog, confirm } = await openDelete()

    await confirm().trigger('click')
    await flushPromises()
    expect(dialog().text()).toContain('remaining 4 unused coupon(s)')
    expect(confirm().element.disabled).toBe(true)
    await dialog().get('input[type="checkbox"]').setValue(true)
    await confirm().trigger('click')
    await flushPromises()
    expect(deleteRequest).toHaveBeenLastCalledWith(`${base}/${template.id}`, { data: { revoke_available: true } })
    expect(dialog().get('[role="alert"]').text()).toContain('2 pending order(s)')
    expect(confirm().element.disabled).toBe(true)
  })
})
