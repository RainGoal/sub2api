/**
 * Pure helpers for the admin invoice UI.
 *
 * Validation mirrors backend/internal/service/payment_invoice_config.go,
 * payment_invoice_service.go and payment_invoice_storage.go so the admin sees
 * the same limits before a request is sent. The backend stays authoritative.
 */
import type {
  InvoiceApplication,
  InvoiceApplicationQuery,
  InvoiceApplicationStatus,
  InvoiceBusinessConfig,
  InvoiceConfig,
  InvoiceStorageConfigInput,
  InvoiceStorageSource,
  InvoiceTaxTier
} from '@/api/admin/invoices'

export const MAX_INVOICE_TAX_TIERS = 20
export const MAX_INVOICE_TAX_RATE = 99.99
export const MAX_INVOICE_NOTICE_CHARS = 10000
export const MIN_INVOICE_ORDERS_PER_APPLICATION = 1
export const MAX_INVOICE_ORDERS_PER_APPLICATION = 200
export const DEFAULT_INVOICE_ORDERS_PER_APPLICATION = 50
export const MAX_INVOICE_RETENTION_DAYS = 3650
export const MAX_INVOICE_STORAGE_PREFIX_BYTES = 440
export const MAX_INVOICE_REASON_CHARS = 4000
export const MAX_INVOICE_NUMBER_CHARS = 100
export const MAX_INVOICE_REMARK_CHARS = 4000
export const MAX_INVOICE_EXTERNAL_URL_LENGTH = 8192
export const MAX_INVOICE_FILE_BYTES = 20 * 1024 * 1024
export const INVOICE_FILE_EXTENSIONS = ['.pdf', '.ofd'] as const
export const DEFAULT_INVOICE_STORAGE_PREFIX = 'invoices/'

export const INVOICE_APPLICATION_STATUSES: InvoiceApplicationStatus[] = [
  'pending',
  'processing',
  'revision_required',
  'issued',
  'cancelled',
  'red_flushed'
]

export const INVOICE_STORAGE_SOURCES: InvoiceStorageSource[] = ['reuse_backup_s3', 'reuse_image_s3', 'custom']

/** Character count that matches Go's utf8.RuneCountInString. */
export function countInvoiceChars(value: string | null | undefined): number {
  return Array.from(value ?? '').length
}

function isFiniteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value)
}

function hasAtMostTwoDecimals(value: number): boolean {
  return Number(value.toFixed(2)) === value
}

function toCents(value: number): number {
  return Math.round(value * 100)
}

/** v-model.number leaves an emptied input as '' rather than null. */
function isBlank(value: unknown): boolean {
  return value === null || value === undefined || value === ''
}

// ==================== Tax tiers ====================

/** Editor rows allow blanks while the admin is typing. */
export interface InvoiceTaxTierDraft {
  min_amount: number | null
  tax_rate_percent: number | null
}

export type InvoiceTierRowError = '' | 'incomplete' | 'invalidMinAmount' | 'invalidTaxRate' | 'duplicateMinAmount'
export type InvoiceTierListError = '' | 'required' | 'tooMany' | 'invalidRows'

export function isInvoiceTierMinAmountValid(value: unknown): value is number {
  return isFiniteNumber(value) && value >= 0 && hasAtMostTwoDecimals(value)
}

export function isInvoiceTaxRateValid(value: unknown): value is number {
  return isFiniteNumber(value) && value >= 0 && value <= MAX_INVOICE_TAX_RATE && hasAtMostTwoDecimals(value)
}

export function invoiceTierRowErrors(rows: InvoiceTaxTierDraft[]): InvoiceTierRowError[] {
  const counts = new Map<number, number>()
  for (const row of rows) {
    if (isInvoiceTierMinAmountValid(row.min_amount)) {
      const key = toCents(row.min_amount)
      counts.set(key, (counts.get(key) ?? 0) + 1)
    }
  }
  return rows.map((row) => {
    if (isBlank(row.min_amount) || isBlank(row.tax_rate_percent)) return 'incomplete'
    if (!isInvoiceTierMinAmountValid(row.min_amount)) return 'invalidMinAmount'
    if (!isInvoiceTaxRateValid(row.tax_rate_percent)) return 'invalidTaxRate'
    if ((counts.get(toCents(row.min_amount)) ?? 0) > 1) return 'duplicateMinAmount'
    return ''
  })
}

export function invoiceTierListError(rows: InvoiceTaxTierDraft[], enabled: boolean): InvoiceTierListError {
  if (rows.length > MAX_INVOICE_TAX_TIERS) return 'tooMany'
  if (invoiceTierRowErrors(rows).some(Boolean)) return 'invalidRows'
  if (enabled && rows.length === 0) return 'required'
  return ''
}

/** Valid rows only, ascending by threshold, as the backend stores them. */
export function sanitizeInvoiceTaxTiers(rows: InvoiceTaxTierDraft[]): InvoiceTaxTier[] {
  const errors = invoiceTierRowErrors(rows)
  return rows
    .filter((_, index) => errors[index] === '')
    .map((row) => ({ min_amount: row.min_amount as number, tax_rate_percent: row.tax_rate_percent as number }))
    .sort((a, b) => a.min_amount - b.min_amount)
}

/** The smallest threshold is the minimum single-order amount for that invoice type. */
export function invoiceTierThreshold(rows: InvoiceTaxTierDraft[]): number | null {
  const tiers = sanitizeInvoiceTaxTiers(rows)
  return tiers.length > 0 ? tiers[0]!.min_amount : null
}

export interface InvoiceTaxInterval {
  from: number
  /** Inclusive upper bound; null means open-ended. */
  to: number | null
  /** Null marks the range below the threshold, where this invoice type is unavailable. */
  rate: number | null
  threshold: boolean
}

/**
 * Expand ascending tiers into readable ranges. Matching takes the largest
 * threshold that does not exceed the amount, so a range ends one cent before
 * the next threshold.
 */
export function describeInvoiceTaxIntervals(tiers: InvoiceTaxTier[]): InvoiceTaxInterval[] {
  const sorted = [...tiers].sort((a, b) => a.min_amount - b.min_amount)
  if (sorted.length === 0) return []
  const out: InvoiceTaxInterval[] = []
  const firstCents = toCents(sorted[0]!.min_amount)
  if (firstCents > 0) {
    out.push({ from: 0, to: (firstCents - 1) / 100, rate: null, threshold: false })
  }
  sorted.forEach((tier, index) => {
    const next = sorted[index + 1]
    out.push({
      from: tier.min_amount,
      to: next ? Math.max(toCents(tier.min_amount), toCents(next.min_amount) - 1) / 100 : null,
      rate: tier.tax_rate_percent,
      threshold: index === 0
    })
  })
  return out
}

// ==================== Formatting ====================

const groupedTwoDecimals = new Intl.NumberFormat('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
const groupedWhole = new Intl.NumberFormat('en-US', { maximumFractionDigits: 0 })

export function formatInvoiceCny(value: number | null | undefined): string {
  return `¥${groupedTwoDecimals.format(isFiniteNumber(value) ? value : 0)}`
}

/** Tier thresholds drop ".00": ¥1,000 and ¥999.99. */
export function formatInvoiceTierAmount(value: number): string {
  if (!isFiniteNumber(value)) return '¥0'
  return `¥${Number.isInteger(value) ? groupedWhole.format(value) : groupedTwoDecimals.format(value)}`
}

export function formatInvoicePercent(value: number | null | undefined): string {
  return String(Number((isFiniteNumber(value) ? value : 0).toFixed(2)))
}

export function formatInvoiceFileSize(bytes: number | null | undefined): string {
  const size = isFiniteNumber(bytes) && bytes > 0 ? bytes : 0
  if (size < 1024) return `${size} B`
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`
  return `${(size / (1024 * 1024)).toFixed(2)} MB`
}

// ==================== Business config ====================

export interface InvoiceBusinessDraft {
  enabled: boolean
  normal_enabled: boolean
  normal_tax_tiers: InvoiceTaxTierDraft[]
  special_enabled: boolean
  special_tax_tiers: InvoiceTaxTierDraft[]
  bonus_keep_percent: number | null
  channel_instance_ids: string[]
  exclusive_channels: boolean
  max_orders_per_application: number | null
  notice_markdown: string
}

export type InvoiceBonusKeepMode = 'none' | 'full' | 'custom'

export function invoiceBonusKeepMode(value: number | null | undefined): InvoiceBonusKeepMode {
  if (value === 0) return 'none'
  if (value === 100) return 'full'
  return 'custom'
}

function tierDrafts(tiers: InvoiceTaxTier[] | null | undefined): InvoiceTaxTierDraft[] {
  return (tiers ?? []).map((tier) => ({ min_amount: tier.min_amount, tax_rate_percent: tier.tax_rate_percent }))
}

export function invoiceBusinessDraftFromConfig(config: InvoiceBusinessConfig): InvoiceBusinessDraft {
  return {
    enabled: !!config.enabled,
    normal_enabled: !!config.normal_enabled,
    normal_tax_tiers: tierDrafts(config.normal_tax_tiers),
    special_enabled: !!config.special_enabled,
    special_tax_tiers: tierDrafts(config.special_tax_tiers),
    bonus_keep_percent: isFiniteNumber(config.bonus_keep_percent) ? config.bonus_keep_percent : 0,
    channel_instance_ids: [...(config.channel_instance_ids ?? [])],
    exclusive_channels: config.exclusive_channels !== false,
    max_orders_per_application: isFiniteNumber(config.max_orders_per_application)
      ? config.max_orders_per_application
      : DEFAULT_INVOICE_ORDERS_PER_APPLICATION,
    notice_markdown: config.notice_markdown ?? ''
  }
}

export interface InvoiceBusinessErrors {
  normal_tax_tiers?: Exclude<InvoiceTierListError, ''>
  special_tax_tiers?: Exclude<InvoiceTierListError, ''>
  bonus_keep_percent?: 'invalid'
  max_orders_per_application?: 'invalid'
  notice_markdown?: 'tooLong'
  channel_instance_ids?: 'unavailable'
}

/** Selected channel IDs that the backend no longer reports as enabled CNY channels. */
export function unavailableInvoiceChannelIds(selected: string[], eligible: { id: string }[]): string[] {
  const known = new Set(eligible.map((channel) => channel.id))
  return selected.filter((id) => !known.has(id))
}

export function validateInvoiceBusinessDraft(
  draft: InvoiceBusinessDraft,
  eligible: { id: string }[]
): InvoiceBusinessErrors {
  const errors: InvoiceBusinessErrors = {}
  const normal = invoiceTierListError(draft.normal_tax_tiers, draft.normal_enabled)
  if (normal) errors.normal_tax_tiers = normal
  const special = invoiceTierListError(draft.special_tax_tiers, draft.special_enabled)
  if (special) errors.special_tax_tiers = special
  const keep = draft.bonus_keep_percent
  if (!isFiniteNumber(keep) || keep < 0 || keep > 100 || !hasAtMostTwoDecimals(keep)) {
    errors.bonus_keep_percent = 'invalid'
  }
  const maxOrders = draft.max_orders_per_application
  if (
    !isFiniteNumber(maxOrders) ||
    !Number.isInteger(maxOrders) ||
    maxOrders < MIN_INVOICE_ORDERS_PER_APPLICATION ||
    maxOrders > MAX_INVOICE_ORDERS_PER_APPLICATION
  ) {
    errors.max_orders_per_application = 'invalid'
  }
  if (countInvoiceChars(draft.notice_markdown) > MAX_INVOICE_NOTICE_CHARS) {
    errors.notice_markdown = 'tooLong'
  }
  // The backend checks channels only while invoicing is enabled.
  if (draft.enabled && unavailableInvoiceChannelIds(draft.channel_instance_ids, eligible).length > 0) {
    errors.channel_instance_ids = 'unavailable'
  }
  return errors
}

export type InvoiceBusinessWarning = 'noChannel' | 'noInvoiceType'

export function invoiceBusinessWarnings(draft: InvoiceBusinessDraft): InvoiceBusinessWarning[] {
  if (!draft.enabled) return []
  const warnings: InvoiceBusinessWarning[] = []
  if (!draft.normal_enabled && !draft.special_enabled) warnings.push('noInvoiceType')
  if (draft.channel_instance_ids.length === 0) warnings.push('noChannel')
  return warnings
}

/** Exactly the ten fields accepted by PUT /admin/invoices/config. */
export function buildInvoiceBusinessPayload(draft: InvoiceBusinessDraft): InvoiceBusinessConfig {
  return {
    enabled: draft.enabled,
    normal_enabled: draft.normal_enabled,
    normal_tax_tiers: sanitizeInvoiceTaxTiers(draft.normal_tax_tiers),
    special_enabled: draft.special_enabled,
    special_tax_tiers: sanitizeInvoiceTaxTiers(draft.special_tax_tiers),
    bonus_keep_percent: isFiniteNumber(draft.bonus_keep_percent) ? draft.bonus_keep_percent : 0,
    channel_instance_ids: [...new Set(draft.channel_instance_ids)],
    exclusive_channels: draft.exclusive_channels,
    max_orders_per_application: isFiniteNumber(draft.max_orders_per_application)
      ? draft.max_orders_per_application
      : DEFAULT_INVOICE_ORDERS_PER_APPLICATION,
    notice_markdown: draft.notice_markdown
  }
}

// ==================== Storage config ====================

export interface InvoiceStorageDraft {
  storage_source: InvoiceStorageSource
  storage_bucket: string
  storage_prefix: string
  storage_endpoint: string
  region: string
  access_key_id: string
  secret_access_key: string
  force_path_style: boolean
  file_retention_days: number | null
}

export function invoiceStorageDraftFromConfig(config: InvoiceConfig): InvoiceStorageDraft {
  const source = INVOICE_STORAGE_SOURCES.includes(config.storage_source) ? config.storage_source : 'reuse_backup_s3'
  return {
    storage_source: source,
    storage_bucket: config.storage_bucket ?? '',
    storage_prefix: config.storage_prefix || DEFAULT_INVOICE_STORAGE_PREFIX,
    storage_endpoint: config.storage_endpoint ?? '',
    region: config.region ?? '',
    access_key_id: '',
    secret_access_key: '',
    force_path_style: !!config.force_path_style,
    file_retention_days: isFiniteNumber(config.file_retention_days) ? config.file_retention_days : 30
  }
}

/** Mirrors normalizeInvoiceStorageConfig: trim slashes, default to "invoices", end with one slash. */
export function normalizeInvoiceStoragePrefix(raw: string): string {
  const trimmed = raw.trim().replace(/^\/+|\/+$/g, '')
  return `${trimmed || 'invoices'}/`
}

export function isValidInvoiceStoragePrefix(raw: string): boolean {
  const prefix = normalizeInvoiceStoragePrefix(raw)
  if (new TextEncoder().encode(prefix).length > MAX_INVOICE_STORAGE_PREFIX_BYTES) return false
  if (/[\\\r\n\0]/.test(prefix)) return false
  return !prefix.split('/').some((segment) => segment === '.' || segment === '..')
}

function parseHttpUrl(raw: string): URL | null {
  try {
    const url = new URL(raw)
    if (url.protocol !== 'http:' && url.protocol !== 'https:') return null
    if (!url.hostname || url.username || url.password) return null
    return url
  } catch {
    return null
  }
}

/** Optional custom endpoint: absolute HTTP(S), no credentials, query or fragment. */
export function isValidInvoiceStorageEndpoint(raw: string): boolean {
  const value = raw.trim()
  if (!value) return true
  const url = parseHttpUrl(value)
  return !!url && url.search === '' && url.hash === '' && !value.includes('#')
}

export interface InvoiceStorageErrors {
  storage_prefix?: 'invalid'
  file_retention_days?: 'invalid'
  storage_endpoint?: 'invalid'
  storage_bucket?: 'required'
  access_key_id?: 'required'
  secret_access_key?: 'required'
}

export function validateInvoiceStorageDraft(
  draft: InvoiceStorageDraft,
  configured: { accessKey: boolean; secretKey: boolean }
): InvoiceStorageErrors {
  const errors: InvoiceStorageErrors = {}
  if (!isValidInvoiceStoragePrefix(draft.storage_prefix)) errors.storage_prefix = 'invalid'
  const days = draft.file_retention_days
  if (!isFiniteNumber(days) || !Number.isInteger(days) || days < 0 || days > MAX_INVOICE_RETENTION_DAYS) {
    errors.file_retention_days = 'invalid'
  }
  if (draft.storage_source === 'custom') {
    if (!isValidInvoiceStorageEndpoint(draft.storage_endpoint)) errors.storage_endpoint = 'invalid'
    // A custom target has no other bucket or credentials to inherit.
    if (!draft.storage_bucket.trim()) errors.storage_bucket = 'required'
    if (!draft.access_key_id.trim() && !configured.accessKey) errors.access_key_id = 'required'
    if (!draft.secret_access_key.trim() && !configured.secretKey) errors.secret_access_key = 'required'
  }
  return errors
}

/** Exactly the nine fields accepted by PUT /admin/invoices/config/storage. */
export function buildInvoiceStoragePayload(draft: InvoiceStorageDraft): InvoiceStorageConfigInput {
  const custom = draft.storage_source === 'custom'
  return {
    storage_source: draft.storage_source,
    storage_bucket: draft.storage_bucket.trim(),
    storage_prefix: normalizeInvoiceStoragePrefix(draft.storage_prefix),
    // Reused sources keep the saved custom target; the backend ignores these fields for them.
    storage_endpoint: custom ? draft.storage_endpoint.trim() : '',
    region: custom ? draft.region.trim() : '',
    access_key_id: custom ? draft.access_key_id.trim() : '',
    secret_access_key: custom ? draft.secret_access_key.trim() : '',
    force_path_style: custom ? draft.force_path_style : false,
    file_retention_days: isFiniteNumber(draft.file_retention_days) ? draft.file_retention_days : 0
  }
}

// ==================== Applications ====================

// processing uses sky: the brand's primary is the same orange family as the pending warning.
export const INVOICE_STATUS_BADGE: Record<InvoiceApplicationStatus, string> = {
  pending: 'badge-warning',
  processing: 'bg-sky-100 text-sky-700 dark:bg-sky-900/30 dark:text-sky-300',
  revision_required: 'badge-purple',
  issued: 'badge-success',
  cancelled: 'badge-gray',
  red_flushed: 'badge-danger'
}

export type InvoiceAdminAction = 'accept' | 'issue' | 'revision' | 'cancel' | 'redFlush' | 'upload'

const ACTIONS_BY_STATUS: Record<InvoiceApplicationStatus, InvoiceAdminAction[]> = {
  pending: ['accept', 'issue', 'revision', 'cancel', 'upload'],
  processing: ['issue', 'revision', 'cancel', 'upload'],
  revision_required: ['cancel'],
  issued: ['issue', 'upload', 'redFlush'],
  cancelled: [],
  red_flushed: []
}

/** State transitions accepted by PaymentInvoiceService and the storage upload check. */
export function invoiceActionsFor(status: InvoiceApplicationStatus | string): InvoiceAdminAction[] {
  return ACTIONS_BY_STATUS[status as InvoiceApplicationStatus] ?? []
}

/** Admins may download in every status that keeps the invoice file. */
export function canDownloadInvoice(app: Pick<InvoiceApplication, 'status' | 'file_name' | 'has_external_url'>): boolean {
  if (app.status === 'cancelled' || app.status === 'red_flushed') return false
  return !!app.file_name || !!app.has_external_url
}

export function sumInvoiceStatusCounts(counts: Partial<Record<string, number>> | null | undefined): number {
  return Object.values(counts ?? {}).reduce<number>((total, value) => total + (isFiniteNumber(value) ? value : 0), 0)
}

export type InvoiceSearchField = 'auto' | 'application_no' | 'title' | 'user_email'

type InvoiceSearchParams = Pick<InvoiceApplicationQuery, 'application_no' | 'title_keyword' | 'user_email'>

/**
 * The list endpoint filters each column separately. In auto mode an e-mail
 * address searches user_email and "INV" followed by a digit searches the
 * application number; anything else matches the title name or tax ID. Chinese
 * tax IDs never start with "I", so they are not mistaken for application numbers.
 */
export function buildInvoiceSearchParams(field: InvoiceSearchField, keyword: string): InvoiceSearchParams {
  const value = keyword.trim()
  if (!value) return {}
  let target: Exclude<InvoiceSearchField, 'auto'> = field === 'auto' ? 'title' : field
  if (field === 'auto') {
    if (value.includes('@')) target = 'user_email'
    else if (/^INV\d/i.test(value)) target = 'application_no'
  }
  if (target === 'user_email') return { user_email: value }
  if (target === 'application_no') return { application_no: value }
  return { title_keyword: value }
}

export type InvoiceReasonError = '' | 'required' | 'tooLong'

export function validateInvoiceReason(reason: string, required: boolean): InvoiceReasonError {
  const value = reason.trim()
  if (required && !value) return 'required'
  if (countInvoiceChars(value) > MAX_INVOICE_REASON_CHARS || value.includes('\0')) return 'tooLong'
  return ''
}

/** Optional delivery link: an absolute HTTP(S) URL without credentials. */
export function isValidInvoiceExternalUrl(raw: string): boolean {
  const value = raw.trim()
  if (!value) return true
  if (value.length > MAX_INVOICE_EXTERNAL_URL_LENGTH) return false
  return parseHttpUrl(value) !== null
}

export interface InvoiceIssueErrors {
  invoice_number?: 'tooLong'
  external_url?: 'invalid'
  admin_remark?: 'tooLong'
}

export function validateInvoiceIssueInput(input: {
  invoice_number: string
  external_url: string
  admin_remark: string
}): InvoiceIssueErrors {
  const errors: InvoiceIssueErrors = {}
  if (countInvoiceChars(input.invoice_number.trim()) > MAX_INVOICE_NUMBER_CHARS) errors.invoice_number = 'tooLong'
  if (!isValidInvoiceExternalUrl(input.external_url)) errors.external_url = 'invalid'
  if (countInvoiceChars(input.admin_remark.trim()) > MAX_INVOICE_REMARK_CHARS) errors.admin_remark = 'tooLong'
  return errors
}

export type InvoiceFileError = '' | 'invalidType' | 'tooLarge' | 'empty'

export function validateInvoiceFile(file: { name: string; size: number }): InvoiceFileError {
  const name = file.name.toLowerCase()
  if (!INVOICE_FILE_EXTENSIONS.some((extension) => name.endsWith(extension))) return 'invalidType'
  if (file.size <= 0) return 'empty'
  if (file.size > MAX_INVOICE_FILE_BYTES) return 'tooLarge'
  return ''
}

/** Text block for pasting into the tax bureau system in one go. */
export function formatInvoiceTitleForCopy(
  app: Pick<
    InvoiceApplication,
    'title_name' | 'tax_id' | 'receiver_email' | 'company_address' | 'company_phone' | 'bank_name' | 'bank_account'
  >,
  labels: Record<'title_name' | 'tax_id' | 'receiver_email' | 'company_address' | 'company_phone' | 'bank_name' | 'bank_account', string>
): string {
  return (Object.keys(labels) as (keyof typeof labels)[])
    .filter((key) => (app[key] ?? '').trim() !== '')
    .map((key) => `${labels[key]}: ${app[key]!.trim()}`)
    .join('\n')
}
