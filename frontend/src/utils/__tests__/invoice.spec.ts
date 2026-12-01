import { describe, expect, it } from 'vitest'

import {
  buildInvoiceBusinessPayload,
  buildInvoiceSearchParams,
  buildInvoiceStoragePayload,
  canDownloadInvoice,
  countInvoiceChars,
  describeInvoiceTaxIntervals,
  formatInvoiceCny,
  formatInvoiceTierAmount,
  formatInvoiceTitleForCopy,
  invoiceActionsFor,
  invoiceBonusKeepMode,
  invoiceBusinessDraftFromConfig,
  invoiceBusinessWarnings,
  invoiceStorageDraftFromConfig,
  invoiceTierListError,
  invoiceTierRowErrors,
  invoiceTierThreshold,
  isValidInvoiceExternalUrl,
  isValidInvoiceStorageEndpoint,
  isValidInvoiceStoragePrefix,
  normalizeInvoiceStoragePrefix,
  sanitizeInvoiceTaxTiers,
  sumInvoiceStatusCounts,
  validateInvoiceBusinessDraft,
  validateInvoiceFile,
  validateInvoiceIssueInput,
  validateInvoiceReason,
  validateInvoiceStorageDraft
} from '../invoice'
import type { InvoiceConfig } from '@/api/admin/invoices'

const config: InvoiceConfig = {
  enabled: true,
  normal_enabled: true,
  normal_tax_tiers: [{ min_amount: 0, tax_rate_percent: 6 }, { min_amount: 1000, tax_rate_percent: 3 }],
  special_enabled: false,
  special_tax_tiers: [],
  bonus_keep_percent: 0,
  channel_instance_ids: ['7'],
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

describe('invoice tax tiers', () => {
  it('renders ranges that end one cent before the next threshold', () => {
    const intervals = describeInvoiceTaxIntervals([
      { min_amount: 1000, tax_rate_percent: 3 },
      { min_amount: 0, tax_rate_percent: 6 }
    ])
    expect(intervals).toEqual([
      { from: 0, to: 999.99, rate: 6, threshold: true },
      { from: 1000, to: null, rate: 3, threshold: false }
    ])
    expect(formatInvoiceTierAmount(intervals[0]!.to!)).toBe('¥999.99')
    expect(formatInvoiceTierAmount(1000)).toBe('¥1,000')
  })

  it('marks amounts below the lowest tier as unavailable instead of 0%', () => {
    const intervals = describeInvoiceTaxIntervals([
      { min_amount: 500, tax_rate_percent: 9 },
      { min_amount: 2000, tax_rate_percent: 6 }
    ])
    expect(intervals[0]).toEqual({ from: 0, to: 499.99, rate: null, threshold: false })
    expect(intervals[1]).toMatchObject({ from: 500, to: 1999.99, rate: 9, threshold: true })
    expect(invoiceTierThreshold([{ min_amount: 2000, tax_rate_percent: 6 }, { min_amount: 500, tax_rate_percent: 9 }])).toBe(500)
  })

  it('flags incomplete, invalid and duplicate rows like the backend', () => {
    expect(invoiceTierRowErrors([
      { min_amount: null, tax_rate_percent: 6 },
      { min_amount: 1.005, tax_rate_percent: 6 },
      { min_amount: 10, tax_rate_percent: 100 },
      { min_amount: 20, tax_rate_percent: 6 },
      { min_amount: 20.0, tax_rate_percent: 3 },
      { min_amount: '' as unknown as number, tax_rate_percent: 3 },
      { min_amount: 30, tax_rate_percent: 99.99 }
    ])).toEqual(['incomplete', 'invalidMinAmount', 'invalidTaxRate', 'duplicateMinAmount', 'duplicateMinAmount', 'incomplete', ''])
  })

  it('requires a tier when the invoice type is enabled and caps the list at 20', () => {
    expect(invoiceTierListError([], true)).toBe('required')
    expect(invoiceTierListError([], false)).toBe('')
    const many = Array.from({ length: 21 }, (_, index) => ({ min_amount: index, tax_rate_percent: 1 }))
    expect(invoiceTierListError(many, false)).toBe('tooMany')
    expect(invoiceTierListError([{ min_amount: 0, tax_rate_percent: null }], false)).toBe('invalidRows')
  })

  it('sorts valid tiers ascending for submission', () => {
    expect(sanitizeInvoiceTaxTiers([
      { min_amount: 1000, tax_rate_percent: 3 },
      { min_amount: 0, tax_rate_percent: 6 }
    ])).toEqual([{ min_amount: 0, tax_rate_percent: 6 }, { min_amount: 1000, tax_rate_percent: 3 }])
  })
})

describe('invoice business config', () => {
  it('round-trips the saved config into exactly the accepted fields', () => {
    const draft = invoiceBusinessDraftFromConfig(config)
    const payload = buildInvoiceBusinessPayload(draft)
    expect(Object.keys(payload).sort()).toEqual([
      'bonus_keep_percent', 'channel_instance_ids', 'enabled', 'exclusive_channels', 'max_orders_per_application',
      'normal_enabled', 'normal_tax_tiers', 'notice_markdown', 'special_enabled', 'special_tax_tiers'
    ])
    expect(payload.normal_tax_tiers).toEqual(config.normal_tax_tiers)
  })

  it('validates retention, order limit, notice length and enabled tiers', () => {
    const draft = invoiceBusinessDraftFromConfig(config)
    draft.special_enabled = true
    draft.bonus_keep_percent = 100.5
    draft.max_orders_per_application = 201
    draft.notice_markdown = '票'.repeat(10001)
    expect(validateInvoiceBusinessDraft(draft, [{ id: '7' }])).toEqual({
      special_tax_tiers: 'required',
      bonus_keep_percent: 'invalid',
      max_orders_per_application: 'invalid',
      notice_markdown: 'tooLong'
    })
  })

  it('blocks unavailable channels only while invoicing is enabled', () => {
    const draft = invoiceBusinessDraftFromConfig({ ...config, channel_instance_ids: ['7', '9'] })
    expect(validateInvoiceBusinessDraft(draft, [{ id: '7' }]).channel_instance_ids).toBe('unavailable')
    draft.enabled = false
    expect(validateInvoiceBusinessDraft(draft, [{ id: '7' }]).channel_instance_ids).toBeUndefined()
  })

  it('warns when invoicing is on without channels or invoice types', () => {
    const draft = invoiceBusinessDraftFromConfig({ ...config, normal_enabled: false, channel_instance_ids: [] })
    expect(invoiceBusinessWarnings(draft)).toEqual(['noInvoiceType', 'noChannel'])
    draft.enabled = false
    expect(invoiceBusinessWarnings(draft)).toEqual([])
  })

  it('maps bonus retention to the quick options', () => {
    expect(invoiceBonusKeepMode(0)).toBe('none')
    expect(invoiceBonusKeepMode(100)).toBe('full')
    expect(invoiceBonusKeepMode(50)).toBe('custom')
  })

  it('counts characters by code point', () => {
    expect(countInvoiceChars('发票😀')).toBe(3)
  })
})

describe('invoice storage config', () => {
  it('normalizes the prefix like the backend', () => {
    expect(normalizeInvoiceStoragePrefix('  /bills/2026// ')).toBe('bills/2026/')
    expect(normalizeInvoiceStoragePrefix('')).toBe('invoices/')
    expect(isValidInvoiceStoragePrefix('a/../b')).toBe(false)
    expect(isValidInvoiceStoragePrefix('a\\b')).toBe(false)
    expect(isValidInvoiceStoragePrefix('x'.repeat(440))).toBe(false)
  })

  it('accepts only plain http(s) endpoints', () => {
    expect(isValidInvoiceStorageEndpoint('')).toBe(true)
    expect(isValidInvoiceStorageEndpoint('https://acc.r2.cloudflarestorage.com')).toBe(true)
    expect(isValidInvoiceStorageEndpoint('https://user:pass@example.com')).toBe(false)
    expect(isValidInvoiceStorageEndpoint('https://example.com/?a=1')).toBe(false)
    expect(isValidInvoiceStorageEndpoint('ftp://example.com')).toBe(false)
  })

  it('requires bucket and first-time credentials for a custom target', () => {
    const draft = invoiceStorageDraftFromConfig({ ...config, storage_source: 'custom' })
    expect(validateInvoiceStorageDraft(draft, { accessKey: false, secretKey: true })).toEqual({
      storage_bucket: 'required',
      access_key_id: 'required'
    })
    draft.file_retention_days = 3651
    expect(validateInvoiceStorageDraft(draft, { accessKey: true, secretKey: true }).file_retention_days).toBe('invalid')
  })

  it('sends only storage fields and drops custom targets for reused sources', () => {
    const draft = invoiceStorageDraftFromConfig(config)
    draft.storage_endpoint = 'https://ignored.example.com'
    draft.access_key_id = 'AKIA'
    const payload = buildInvoiceStoragePayload(draft)
    expect(payload).toEqual({
      storage_source: 'reuse_backup_s3', storage_bucket: '', storage_prefix: 'invoices/', storage_endpoint: '',
      region: '', access_key_id: '', secret_access_key: '', force_path_style: false, file_retention_days: 30
    })
  })
})

describe('invoice applications', () => {
  it('offers only transitions the backend accepts', () => {
    expect(invoiceActionsFor('pending')).toEqual(['accept', 'issue', 'revision', 'cancel', 'upload'])
    expect(invoiceActionsFor('processing')).toEqual(['issue', 'revision', 'cancel', 'upload'])
    expect(invoiceActionsFor('revision_required')).toEqual(['cancel'])
    expect(invoiceActionsFor('issued')).toEqual(['issue', 'upload', 'redFlush'])
    expect(invoiceActionsFor('red_flushed')).toEqual([])
    expect(invoiceActionsFor('unknown')).toEqual([])
  })

  it('allows downloads while a file or link exists and the application is open', () => {
    expect(canDownloadInvoice({ status: 'processing', file_name: 'a.pdf', has_external_url: false })).toBe(true)
    expect(canDownloadInvoice({ status: 'issued', file_name: '', has_external_url: true })).toBe(true)
    expect(canDownloadInvoice({ status: 'cancelled', file_name: 'a.pdf', has_external_url: true })).toBe(false)
    expect(canDownloadInvoice({ status: 'issued', file_name: '', has_external_url: false })).toBe(false)
  })

  it('routes auto search to the matching backend filter', () => {
    expect(buildInvoiceSearchParams('auto', ' owner@example.com ')).toEqual({ user_email: 'owner@example.com' })
    expect(buildInvoiceSearchParams('auto', 'inv20261201ab')).toEqual({ application_no: 'inv20261201ab' })
    expect(buildInvoiceSearchParams('auto', 'Invent Ltd')).toEqual({ title_keyword: 'Invent Ltd' })
    expect(buildInvoiceSearchParams('auto', '91310000MA1FL0000X')).toEqual({ title_keyword: '91310000MA1FL0000X' })
    expect(buildInvoiceSearchParams('user_email', 'abc')).toEqual({ user_email: 'abc' })
    expect(buildInvoiceSearchParams('auto', '   ')).toEqual({})
  })

  it('validates reasons, issue input and invoice files', () => {
    expect(validateInvoiceReason('  ', true)).toBe('required')
    expect(validateInvoiceReason('', false)).toBe('')
    expect(validateInvoiceReason('因'.repeat(4001), false)).toBe('tooLong')
    expect(validateInvoiceIssueInput({ invoice_number: '1'.repeat(101), external_url: 'javascript:alert(1)', admin_remark: '' }))
      .toEqual({ invoice_number: 'tooLong', external_url: 'invalid' })
    expect(isValidInvoiceExternalUrl('https://fapiao.example.com/a.pdf')).toBe(true)
    expect(validateInvoiceFile({ name: 'INVOICE.PDF', size: 10 })).toBe('')
    expect(validateInvoiceFile({ name: 'invoice.ofd', size: 20 * 1024 * 1024 + 1 })).toBe('tooLarge')
    expect(validateInvoiceFile({ name: 'invoice.png', size: 10 })).toBe('invalidType')
    expect(validateInvoiceFile({ name: 'invoice.pdf', size: 0 })).toBe('empty')
  })

  it('formats amounts, totals and the copy block', () => {
    expect(formatInvoiceCny(1212)).toBe('¥1,212.00')
    expect(sumInvoiceStatusCounts({ pending: 2, issued: 8 })).toBe(10)
    expect(formatInvoiceTitleForCopy(
      { title_name: '示例科技有限公司', tax_id: '91310000MA1FL0000X', receiver_email: 'a@b.cn', company_address: '', company_phone: '', bank_name: '', bank_account: '' },
      { title_name: '名称', tax_id: '税号', receiver_email: '邮箱', company_address: '地址', company_phone: '电话', bank_name: '开户行', bank_account: '账号' }
    )).toBe('名称: 示例科技有限公司\n税号: 91310000MA1FL0000X\n邮箱: a@b.cn')
  })
})
