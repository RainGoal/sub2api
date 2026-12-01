import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import InvoiceTaxTierEditor from '../InvoiceTaxTierEditor.vue'
import InvoiceBusinessConfigCard from '../InvoiceBusinessConfigCard.vue'
import InvoiceStorageConfigCard from '../InvoiceStorageConfigCard.vue'
import type { InvoiceConfig } from '@/api/admin/invoices'

const { updateConfig, updateStorageConfig, testStorage, showSuccess } = vi.hoisted(() => ({
  updateConfig: vi.fn(), updateStorageConfig: vi.fn(), testStorage: vi.fn(), showSuccess: vi.fn()
}))
vi.mock('@/api/admin/invoices', () => ({ adminInvoicesAPI: { updateConfig, updateStorageConfig, testStorage } }))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showSuccess, showError: vi.fn(), showInfo: vi.fn() }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string, params?: Record<string, unknown>) => (params ? `${key} ${JSON.stringify(params)}` : key) })
}))

const stubs = { TotpStepUpDialog: true, Teleport: true }

const config: InvoiceConfig = {
  enabled: false,
  normal_enabled: true,
  normal_tax_tiers: [{ min_amount: 0, tax_rate_percent: 6 }, { min_amount: 1000, tax_rate_percent: 3 }],
  special_enabled: false,
  special_tax_tiers: [],
  bonus_keep_percent: 0,
  channel_instance_ids: [],
  exclusive_channels: true,
  max_orders_per_application: 50,
  notice_markdown: '',
  storage_source: 'reuse_backup_s3',
  storage_bucket: '',
  storage_prefix: 'invoices/',
  storage_endpoint: '',
  region: '',
  force_path_style: false,
  file_retention_days: 30
}

const channels = [{ id: '7', name: 'Company EasyPay', provider_key: 'easypay', supported_types: ['alipay', 'wxpay'], currency: 'CNY' }]

describe('InvoiceTaxTierEditor', () => {
  it('previews ranges, marks the threshold and ignores unchanged partial input', async () => {
    const wrapper = mount(InvoiceTaxTierEditor, {
      props: { modelValue: [{ min_amount: 500, tax_rate_percent: 9 }, { min_amount: 2000, tax_rate_percent: 6 }], enabled: true, invoiceType: 'special' }
    })
    const chips = wrapper.findAll('[data-testid="invoice-tier-interval"]').map((chip) => chip.text())
    expect(chips[0]).toContain('admin.invoices.settings.tiers.previewBelow')
    expect(chips[0]).toContain('¥499.99')
    expect(chips[1]).toContain('"to":"¥1,999.99"')
    expect(chips[2]).toContain('admin.invoices.settings.tiers.previewOpen')
    expect(wrapper.get('[data-testid="invoice-tier-threshold"]').text()).toContain('"amount":"¥500"')
    expect(wrapper.text()).toContain('admin.invoices.settings.tiers.thresholdBadge')

    const min = wrapper.findAll('[data-testid="invoice-tier-min"]')[0]!
    await min.setValue('500')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    await min.setValue('600')
    expect(wrapper.emitted('update:modelValue')![0]![0]).toEqual([
      { min_amount: 600, tax_rate_percent: 9 }, { min_amount: 2000, tax_rate_percent: 6 }
    ])

    await wrapper.get('[data-testid="invoice-tier-add-special"]').trigger('click')
    expect(wrapper.emitted('update:modelValue')![1]![0]).toHaveLength(3)
    await wrapper.findAll('[data-testid="invoice-tier-remove"]')[1]!.trigger('click')
    expect(wrapper.emitted('update:modelValue')![2]![0]).toEqual([{ min_amount: 500, tax_rate_percent: 9 }])
  })

  it('explains that an enabled type needs a tier', () => {
    const wrapper = mount(InvoiceTaxTierEditor, { props: { modelValue: [], enabled: true, invoiceType: 'normal', listError: 'required' } })
    expect(wrapper.text()).toContain('admin.invoices.settings.tiers.required')
  })
})

describe('InvoiceBusinessConfigCard', () => {
  beforeEach(() => vi.clearAllMocks())

  it('blocks saving invalid rows and sends only business fields once valid', async () => {
    const saved = { ...config, enabled: true, channel_instance_ids: ['7'] }
    let resolveSave: (value: InvoiceConfig) => void = () => {}
    updateConfig.mockReturnValue(new Promise((resolve) => { resolveSave = resolve }))
    const wrapper = mount(InvoiceBusinessConfigCard, { props: { config, channels } })

    expect(wrapper.get('[data-testid="invoice-business-save"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-testid="invoice-enabled"]').trigger('click')
    await wrapper.get('[data-testid="invoice-tier-add-normal"]').trigger('click')
    await wrapper.get('[data-testid="invoice-business-save"]').trigger('click')
    expect(updateConfig).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="invoice-business-error"]').text()).toBe('admin.invoices.settings.fixErrors')

    await wrapper.findAll('[data-testid="invoice-tier-remove"]')[2]!.trigger('click')
    await wrapper.get('[data-testid="invoice-channel-7"] input').setValue(true)
    expect(wrapper.find('[data-testid="invoice-business-warnings"]').exists()).toBe(false)
    await wrapper.get('[data-testid="invoice-bonus-custom"]').trigger('click')
    expect(wrapper.get<HTMLInputElement>('[data-testid="invoice-bonus-custom-input"]').element.value).toBe('50')
    await wrapper.get('[data-testid="invoice-bonus-none"]').trigger('click')

    await wrapper.get('[data-testid="invoice-business-save"]').trigger('click')
    await wrapper.get('[data-testid="invoice-business-save"]').trigger('click')
    expect(updateConfig).toHaveBeenCalledOnce()
    expect(updateConfig).toHaveBeenCalledWith({
      enabled: true, normal_enabled: true, normal_tax_tiers: config.normal_tax_tiers, special_enabled: false,
      special_tax_tiers: [], bonus_keep_percent: 0, channel_instance_ids: ['7'], exclusive_channels: true,
      max_orders_per_application: 50, notice_markdown: ''
    })
    resolveSave(saved)
    await flushPromises()
    expect(wrapper.emitted('saved')![0]![0]).toEqual(saved)
    expect(showSuccess).toHaveBeenCalledWith('admin.invoices.settings.business.saved')
  })

  it('names the rejected field from INVALID_INVOICE_CONFIG', async () => {
    updateConfig.mockRejectedValue({ status: 400, reason: 'INVALID_INVOICE_CONFIG', metadata: { field: 'channel_instance_ids' } })
    const wrapper = mount(InvoiceBusinessConfigCard, { props: { config, channels } })
    await wrapper.get('[data-testid="invoice-max-orders"]').setValue(80)
    await wrapper.get('[data-testid="invoice-business-save"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="invoice-business-error"]').text())
      .toBe('admin.invoices.errors.INVALID_INVOICE_CONFIG {"field":"channel_instance_ids"}')
  })

  it('lists selected channels that are no longer eligible', () => {
    const wrapper = mount(InvoiceBusinessConfigCard, {
      props: { config: { ...config, enabled: true, channel_instance_ids: ['7', '12'] }, channels }
    })
    expect(wrapper.get('[data-testid="invoice-channels-unavailable"]').text()).toContain('#12')
  })
})

describe('InvoiceStorageConfigCard', () => {
  beforeEach(() => vi.clearAllMocks())

  it('tests the unsaved form and saves through step-up without echoing secrets', async () => {
    testStorage.mockResolvedValue({ success: true })
    updateStorageConfig.mockResolvedValue({ ...config, storage_source: 'custom', access_key_id_configured: true, secret_access_key_configured: true })
    const wrapper = mount(InvoiceStorageConfigCard, { props: { config }, global: { stubs } })

    await wrapper.get('[data-testid="invoice-storage-source-custom"] input').setValue(true)
    expect(wrapper.find('[data-testid="invoice-storage-custom"]').exists()).toBe(true)
    await wrapper.get('[data-testid="invoice-storage-test"]').trigger('click')
    expect(testStorage).not.toHaveBeenCalled()

    await wrapper.get('[data-testid="invoice-storage-bucket"]').setValue('fapiao')
    await wrapper.get('[data-testid="invoice-storage-endpoint"]').setValue('https://acc.r2.cloudflarestorage.com')
    await wrapper.get('[data-testid="invoice-storage-ak"]').setValue(' AKID ')
    await wrapper.get('[data-testid="invoice-storage-sk"]').setValue('secret')
    await wrapper.get('[data-testid="invoice-storage-test"]').trigger('click')
    await flushPromises()
    const candidate = {
      storage_source: 'custom', storage_bucket: 'fapiao', storage_prefix: 'invoices/',
      storage_endpoint: 'https://acc.r2.cloudflarestorage.com', region: '', access_key_id: 'AKID',
      secret_access_key: 'secret', force_path_style: false, file_retention_days: 30
    }
    expect(testStorage).toHaveBeenCalledWith(candidate)
    expect(wrapper.get('[data-testid="invoice-storage-test-result"]').text()).toContain('admin.invoices.settings.storage.testSuccess')

    await wrapper.get('[data-testid="invoice-storage-save"]').trigger('click')
    await flushPromises()
    expect(updateStorageConfig).toHaveBeenCalledWith(candidate)
    expect(wrapper.emitted('saved')).toHaveLength(1)
  })

  it('stays quiet when the step-up prompt is dismissed', async () => {
    const { StepUpCancelledError } = await import('@/composables/useStepUp')
    updateStorageConfig.mockRejectedValue(new StepUpCancelledError())
    const wrapper = mount(InvoiceStorageConfigCard, { props: { config }, global: { stubs } })
    await wrapper.get('[data-testid="invoice-storage-retention"]').setValue(0)
    expect(wrapper.text()).toContain('admin.invoices.settings.storage.retentionForever')
    await wrapper.get('[data-testid="invoice-storage-save"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="invoice-storage-error"]').exists()).toBe(false)
  })
})
