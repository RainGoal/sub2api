import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import InvoiceApplicationDialog from '../InvoiceApplicationDialog.vue'
import type { InvoiceApplication } from '@/api/admin/invoices'

const api = vi.hoisted(() => ({
  getApplication: vi.fn(), accept: vi.fn(), requestRevision: vi.fn(), issue: vi.fn(),
  cancel: vi.fn(), redFlush: vi.fn(), uploadFile: vi.fn(), getDownload: vi.fn()
}))
const { copyToClipboard, showSuccess } = vi.hoisted(() => ({ copyToClipboard: vi.fn(), showSuccess: vi.fn() }))
vi.mock('@/api/admin/invoices', () => ({ adminInvoicesAPI: api }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard }) }))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showSuccess, showError: vi.fn(), showInfo: vi.fn() }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string, params?: Record<string, unknown>) => (params ? `${key} ${JSON.stringify(params)}` : key) })
}))

const stubs = { BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' } }

function application(overrides: Partial<InvoiceApplication> = {}): InvoiceApplication {
  return {
    id: 5, application_no: 'INV20261201ABCDEF', user_id: 11, user_email: 'owner@example.com', invoice_type: 'special',
    title_type: 'company', title_name: '示例科技有限公司', tax_id: '91310000MA1FL0000X', receiver_email: 'finance@example.com',
    company_address: '上海市浦东新区', company_phone: '021-12345678', bank_name: '招商银行', bank_account: '6214000000000000',
    total_amount_cny: 1212, order_count: 2, status: 'pending', invoice_number: '', file_expired: false, has_external_url: false,
    revision_reason: '', cancel_reason: '', processed_at: null, issued_at: null, red_flushed_at: null,
    created_at: '2026-12-01T08:00:00Z', updated_at: '2026-12-01T08:00:00Z',
    orders: [{
      order_id: 31, out_trade_no: 'P20261201001', order_type: 'balance', invoice_type: 'special', tax_rate: 9,
      match_base_cny: 500, tax_deduct_usd: 45, tax_surcharge_cny: 0, invoice_amount_cny: 500, bonus_keep_percent: 0,
      pay_amount: 500, payment_type: 'alipay', provider_name: 'Company EasyPay', paid_at: '2026-12-01T07:00:00Z',
      created_at: '2026-12-01T06:59:00Z', is_active: true
    }],
    ...overrides
  }
}

function mountDialog() {
  return mount(InvoiceApplicationDialog, { props: { applicationId: 5 }, global: { stubs } })
}

describe('InvoiceApplicationDialog', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    copyToClipboard.mockResolvedValue(true)
  })

  it('shows pending actions, copies title fields and accepts once', async () => {
    api.getApplication.mockResolvedValue(application())
    let finish: (value: InvoiceApplication) => void = () => {}
    api.accept.mockReturnValue(new Promise((resolve) => { finish = resolve }))
    const wrapper = mountDialog()
    await flushPromises()

    expect(wrapper.find('[data-testid="invoice-action-accept"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="invoice-action-red-flush"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('admin.invoices.orders.taxDeduct {"amount":"$45.00"}')

    await wrapper.get('[data-testid="invoice-copy-tax_id"]').trigger('click')
    expect(copyToClipboard).toHaveBeenCalledWith('91310000MA1FL0000X', 'admin.invoices.detail.copied {"field":"admin.invoices.fields.tax_id"}')

    await wrapper.get('[data-testid="invoice-action-accept"]').trigger('click')
    await wrapper.get('[data-testid="invoice-action-accept"]').trigger('click')
    expect(api.accept).toHaveBeenCalledOnce()
    finish(application({ status: 'processing' }))
    await flushPromises()
    expect(wrapper.emitted('changed')).toHaveLength(1)
    expect(wrapper.find('[data-testid="invoice-action-accept"]').exists()).toBe(false)
    expect(showSuccess).toHaveBeenCalledWith('admin.invoices.actions.acceptSuccess')
  })

  it('requires a reason before requesting a revision', async () => {
    api.getApplication.mockResolvedValue(application({ status: 'processing' }))
    api.requestRevision.mockResolvedValue(application({ status: 'revision_required', revision_reason: '税号有误' }))
    const wrapper = mountDialog()
    await flushPromises()

    await wrapper.get('[data-testid="invoice-action-revision"]').trigger('click')
    expect(wrapper.get('[data-testid="invoice-reason-submit"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-testid="invoice-action-reason"]').setValue('  税号有误  ')
    await wrapper.get('[data-testid="invoice-reason-submit"]').trigger('click')
    await flushPromises()
    expect(api.requestRevision).toHaveBeenCalledWith(5, '税号有误')
    expect(wrapper.text()).toContain('admin.invoices.detail.revisionReason')
  })

  it('voids an issued invoice only after the reason and confirmation', async () => {
    api.getApplication.mockResolvedValue(application({ status: 'issued', invoice_number: 'N123' }))
    api.redFlush.mockResolvedValue(application({ status: 'red_flushed', cancel_reason: 'refund' }))
    const wrapper = mountDialog()
    await flushPromises()

    expect(wrapper.find('[data-testid="invoice-action-cancel"]').exists()).toBe(false)
    await wrapper.get('[data-testid="invoice-action-red-flush"]').trigger('click')
    await wrapper.get('[data-testid="invoice-action-reason"]').setValue('refund')
    expect(wrapper.get('[data-testid="invoice-reason-submit"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-testid="invoice-red-flush-confirm"]').setValue(true)
    await wrapper.get('[data-testid="invoice-reason-submit"]').trigger('click')
    await flushPromises()
    expect(api.redFlush).toHaveBeenCalledWith(5, 'refund')
    expect(wrapper.text()).toContain('admin.invoices.actions.finalHint.red_flushed')
  })

  it('uploads the picked file before confirming the invoice', async () => {
    api.getApplication.mockResolvedValue(application({ status: 'processing' }))
    api.uploadFile.mockResolvedValue({ file_name: 'invoice.pdf', file_size: 8 })
    api.issue.mockResolvedValue(application({ status: 'issued', file_name: 'invoice.pdf', invoice_number: 'N123' }))
    const wrapper = mountDialog()
    await flushPromises()

    const input = wrapper.get<HTMLInputElement>('[data-testid="invoice-file-input"]')
    const file = new File(['%PDF-1.7'], 'invoice.pdf', { type: 'application/pdf' })
    Object.defineProperty(input.element, 'files', { value: [file], configurable: true })
    await input.trigger('change')
    expect(wrapper.find('[data-testid="invoice-file-selected"]').exists()).toBe(true)

    await wrapper.get('[data-testid="invoice-action-issue"]').trigger('click')
    await wrapper.get('[data-testid="invoice-issue-number"]').setValue(' N123 ')
    await wrapper.get('[data-testid="invoice-issue-url"]').setValue('ftp://bad')
    expect(wrapper.get('[data-testid="invoice-issue-submit"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-testid="invoice-issue-url"]').setValue('')
    await wrapper.get('[data-testid="invoice-issue-submit"]').trigger('click')
    await flushPromises()

    expect(api.uploadFile).toHaveBeenCalledWith(5, file, expect.any(Function))
    expect(api.issue).toHaveBeenCalledWith(5, { invoice_number: 'N123', external_url: '', admin_remark: '' })
    expect(api.uploadFile.mock.invocationCallOrder[0]).toBeLessThan(api.issue.mock.invocationCallOrder[0]!)
    expect(showSuccess).toHaveBeenCalledWith('admin.invoices.actions.issueSuccess')
  })

  it('rejects unsupported files before uploading', async () => {
    api.getApplication.mockResolvedValue(application())
    const wrapper = mountDialog()
    await flushPromises()
    const input = wrapper.get<HTMLInputElement>('[data-testid="invoice-file-input"]')
    Object.defineProperty(input.element, 'files', { value: [new File(['x'], 'invoice.png')], configurable: true })
    await input.trigger('change')
    expect(wrapper.get('[data-testid="invoice-file-error"]').text()).toBe('admin.invoices.file.errors.invalidType')
    expect(api.uploadFile).not.toHaveBeenCalled()
  })

  it('reloads the application when another admin changed its status', async () => {
    api.getApplication.mockResolvedValueOnce(application()).mockResolvedValueOnce(application({ status: 'cancelled' }))
    api.accept.mockRejectedValue({ status: 409, reason: 'INVOICE_INVALID_STATUS' })
    const wrapper = mountDialog()
    await flushPromises()
    await wrapper.get('[data-testid="invoice-action-accept"]').trigger('click')
    await flushPromises()
    expect(api.getApplication).toHaveBeenCalledTimes(2)
    expect(wrapper.get('[data-testid="invoice-action-error"]').text()).toContain('admin.invoices.errors.INVOICE_INVALID_STATUS')
    expect(wrapper.text()).toContain('admin.invoices.actions.finalHint.cancelled')
  })

  it('shows a permission message when the detail is forbidden', async () => {
    api.getApplication.mockRejectedValue({ status: 403 })
    const wrapper = mountDialog()
    await flushPromises()
    expect(wrapper.get('[data-testid="invoice-detail-error"]').text()).toContain('admin.invoices.errors.forbidden')
  })
})
