import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh'
import type { OrderCouponSummary, PaymentOrder } from '@/types/payment'
import AdminOrdersView from '../AdminOrdersView.vue'

const { getOrders, getOrder, refundOrder } = vi.hoisted(() => ({ getOrders: vi.fn(), getOrder: vi.fn(), refundOrder: vi.fn() }))
vi.mock('@/api/admin/payment', () => {
  const adminPaymentAPI = { getOrders, getOrder, refundOrder }
  return { adminPaymentAPI, default: adminPaymentAPI }
})
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn() }) }))

const order: PaymentOrder = {
  id: 7, status: 'COMPLETED', user_id: 12, amount: 80, pay_amount: 80, fee_rate: 0,
  currency: 'CNY', payment_type: 'alipay', out_trade_no: 'trade-7', order_type: 'balance',
  created_at: '2026-12-01T00:00:00Z', expires_at: '2026-12-02T00:00:00Z', refund_amount: 0
}
const coupon: OrderCouponSummary = {
  user_coupon_id: 3, coupon_name: 'Welcome', grant_note: 'Thank you', discount_type: 'percent',
  discount_value: 20, currency: 'CNY', original_pay_base: 100, discount_amount: 20, status: 'consumed'
}

async function mountOrders(item: PaymentOrder) {
  getOrders.mockResolvedValue({ data: { items: [item], total: 1 } })
  const wrapper = mount(AdminOrdersView, {
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh } })],
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' },
        Pagination: true,
        Select: true,
        InvoiceRefundBlockedDialog: true
      }
    }
  })
  await flushPromises()
  return wrapper
}

async function openRefund(item: PaymentOrder) {
  const wrapper = await mountOrders(item)
  await wrapper.findAll('button').find(button => button.text() === zh.payment.admin.refund)!.trigger('click')
  return wrapper
}

describe('AdminOrdersView coupon display', () => {
  it.each([
    { name: 'coupon only', total: 10, bonus: 1, credit: 1, expectedGift: '' },
    { name: 'coupon and tier gift', total: 12, bonus: 3, credit: 1, expectedGift: '含赠送 $2.00' },
    { name: 'legacy rounding difference', total: 10, bonus: 1.01, credit: undefined, expectedGift: '' }
  ])('renders a compact amount cell and opens details for $name', async ({ total, bonus, credit, expectedGift }) => {
    const longName = '惊喜九折券'.repeat(12)
    const note = '完整赠券寄语'.repeat(20) + '\n祝使用愉快'
    const item = {
      ...order, amount: total, pay_amount: 9, bonus_amount: bonus,
      coupon: { ...coupon, coupon_name: longName, grant_note: note, original_pay_base: 10, discount_amount: 1, credit_bonus_usd: credit }
    }
    getOrder.mockResolvedValue({ data: { order: item } })
    const wrapper = await mountOrders(item)

    const capsule = wrapper.get('tbody button[title]')
    const amountCell = capsule.element.closest('td')!
    expect(capsule.text()).toContain('-¥1.00')
    expect(capsule.get('.truncate').text()).toBe(longName)
    expect(capsule.attributes('title')).toBe(`${longName}\n原价基数 ¥10.00\n券抵扣 ¥1.00\n已核销\n赠券寄语: ${note}`)
    expect(amountCell.firstElementChild?.childElementCount).toBe(2)
    expect(amountCell.querySelector('s')?.textContent?.trim()).toBe('¥10.00')
    expect(amountCell.textContent).toContain(`到账金额: $${total.toFixed(2)}`)
    expect(amountCell.textContent).not.toContain(note)
    if (expectedGift) expect(amountCell.textContent).toContain(expectedGift)
    else expect(amountCell.textContent).not.toContain('含赠送')

    await capsule.trigger('click')
    await flushPromises()
    expect(getOrder).toHaveBeenLastCalledWith(item.id)
    expect(wrapper.get('section').text()).toContain(note)
    expect(wrapper.text().match(/含赠送/g)?.length ?? 0).toBe(expectedGift ? 2 : 0)
    wrapper.unmount()
  })
})

describe('AdminOrdersView coupon refund', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    refundOrder.mockResolvedValue({ data: { success: true } })
  })

  it.each([false, true])('forwards return_coupon=%s for a redeemed coupon', async (checked) => {
    const wrapper = await openRefund({ ...order, coupon })
    const checkbox = wrapper.get<HTMLInputElement>('input[name="return_coupon"]')
    expect(checkbox.element.checked).toBe(false)
    if (checked) await checkbox.setValue(true)
    await wrapper.get('textarea').setValue('Customer request')
    await wrapper.get('#refund-form').trigger('submit')
    await flushPromises()

    expect(refundOrder).toHaveBeenCalledWith(7, {
      amount: 80, reason: 'Customer request', deduct_balance: true, force: false, return_coupon: checked
    })
    wrapper.unmount()
  })

  it.each([undefined, { ...coupon, status: 'refunded_returned' as const }])('omits the option when there is no redeemed coupon', async (coupon) => {
    const wrapper = await openRefund({ ...order, coupon })
    expect(wrapper.find('input[name="return_coupon"]').exists()).toBe(false)
    await wrapper.get('textarea').setValue('Customer request')
    await wrapper.get('#refund-form').trigger('submit')
    await flushPromises()

    expect(refundOrder).toHaveBeenCalledWith(7, { amount: 80, reason: 'Customer request', deduct_balance: true, force: false })
    wrapper.unmount()
  })
})
