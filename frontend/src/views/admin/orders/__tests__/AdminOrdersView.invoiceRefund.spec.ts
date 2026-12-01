import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const { getOrders, refundOrder, showError } = vi.hoisted(() => ({ getOrders: vi.fn(), refundOrder: vi.fn(), showError: vi.fn() }))
vi.mock('@/api/admin/payment', () => {
  const adminPaymentAPI = { getOrders, refundOrder }
  return { adminPaymentAPI, default: adminPaymentAPI }
})
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess: vi.fn() }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key })
}))

import AdminOrdersView from '../AdminOrdersView.vue'

const order = { id: 7, status: 'COMPLETED', amount: 470, pay_amount: 500, currency: 'CNY', payment_type: 'alipay' }

const stubs = {
  AppLayout: { template: '<div><slot /></div>' },
  OrderTable: { props: ['orders'], template: '<div><div v-for="row in orders" :key="row.id"><slot name="actions" :row="row" /></div></div>' },
  Pagination: true,
  BaseDialog: true,
  Select: true,
  AdminRefundDialog: {
    props: ['show'],
    emits: ['confirm'],
    template: '<button v-if="show" data-testid="refund-confirm" @click="$emit(\'confirm\', { amount: 500, reason: \'r\', deduct_balance: true, force: false })" />'
  },
  InvoiceRefundBlockedDialog: { props: ['block'], template: '<div data-testid="blocked">{{ block ? JSON.stringify(block) : \'\' }}</div>' }
}

describe('AdminOrdersView invoice refund block', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getOrders.mockResolvedValue({ data: { items: [order], total: 1 } })
  })

  it('points to the blocking invoice application instead of a generic error', async () => {
    refundOrder.mockRejectedValue({
      status: 409, reason: 'INVOICE_REFUND_BLOCKED',
      metadata: { application_id: '42', application_no: 'INV20261201X', invoice_status: 'issued', order_id: '7' }
    })
    const wrapper = mount(AdminOrdersView, { global: { stubs } })
    await flushPromises()

    const refund = wrapper.findAll('button').find((button) => button.text().includes('payment.admin.refund'))!
    await refund.trigger('click')
    await wrapper.get('[data-testid="refund-confirm"]').trigger('click')
    await flushPromises()

    expect(showError).not.toHaveBeenCalled()
    expect(wrapper.find('[data-testid="refund-confirm"]').exists()).toBe(false)
    expect(JSON.parse(wrapper.get('[data-testid="blocked"]').text())).toEqual({
      applicationId: 42, applicationNo: 'INV20261201X', invoiceStatus: 'issued'
    })
  })

  it('keeps the generic error for other refund failures', async () => {
    refundOrder.mockRejectedValue({ status: 400, reason: 'REFUND_FAILED', message: 'failed' })
    const wrapper = mount(AdminOrdersView, { global: { stubs } })
    await flushPromises()
    const refund = wrapper.findAll('button').find((button) => button.text().includes('payment.admin.refund'))!
    await refund.trigger('click')
    await wrapper.get('[data-testid="refund-confirm"]').trigger('click')
    await flushPromises()
    expect(showError).toHaveBeenCalledOnce()
    expect(wrapper.get('[data-testid="blocked"]').text()).toBe('')
  })
})
