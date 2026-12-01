import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import InvoiceRefundBlockedDialog from '../InvoiceRefundBlockedDialog.vue'
import { parseInvoiceRefundBlock } from '../invoiceErrors'

const { push } = vi.hoisted(() => ({ push: vi.fn() }))
vi.mock('vue-router', () => ({ useRouter: () => ({ push }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string, params?: Record<string, unknown>) => (params ? `${key} ${JSON.stringify(params)}` : key) })
}))

const stubs = { BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' } }

describe('invoice refund block', () => {
  it('parses only INVOICE_REFUND_BLOCKED errors', () => {
    expect(parseInvoiceRefundBlock({ reason: 'REFUND_FAILED' })).toBeNull()
    expect(parseInvoiceRefundBlock({
      status: 409, reason: 'INVOICE_REFUND_BLOCKED',
      metadata: { application_id: '42', application_no: 'INV20261201X', invoice_status: 'issued', order_id: '7' }
    })).toEqual({ applicationId: 42, applicationNo: 'INV20261201X', invoiceStatus: 'issued' })
    expect(parseInvoiceRefundBlock({ reason: 'INVOICE_REFUND_BLOCKED' })?.applicationId).toBeNull()
  })

  it('explains the block and links to the application', async () => {
    const wrapper = mount(InvoiceRefundBlockedDialog, {
      props: { block: { applicationId: 42, applicationNo: 'INV20261201X', invoiceStatus: 'issued' } },
      global: { stubs }
    })
    expect(wrapper.text()).toContain('admin.invoices.refundBlock.issued {"no":"INV20261201X"}')
    await wrapper.get('[data-testid="invoice-refund-blocked-open"]').trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(1)
    expect(push).toHaveBeenCalledWith({ path: '/admin/orders/invoices', query: { application_id: '42' } })
  })

  it('asks to cancel an application that is not issued yet', () => {
    const wrapper = mount(InvoiceRefundBlockedDialog, {
      props: { block: { applicationId: 42, applicationNo: 'INV20261201X', invoiceStatus: 'pending' } },
      global: { stubs }
    })
    expect(wrapper.text()).toContain('admin.invoices.refundBlock.active')
  })
})
