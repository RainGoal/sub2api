/**
 * Admin invoice API.
 *
 * Mirrors backend/internal/handler/admin/payment_invoice_handler.go and the
 * routes in backend/internal/server/routes/payment_invoice.go. The two config
 * writes decode with DisallowUnknownFields, so each payload builder must send
 * exactly the fields of its own section.
 */
import { apiClient } from '../client'

export type InvoiceType = 'normal' | 'special'
export type InvoiceTitleType = 'company' | 'personal'
export type InvoiceOrderType = 'balance' | 'subscription'
export type InvoiceStorageSource = 'reuse_backup_s3' | 'reuse_image_s3' | 'custom'
export type InvoiceApplicationStatus =
  | 'pending'
  | 'processing'
  | 'revision_required'
  | 'issued'
  | 'cancelled'
  | 'red_flushed'

export interface InvoiceTaxTier {
  min_amount: number
  tax_rate_percent: number
}

export interface InvoiceEligibleChannel {
  id: string
  name: string
  provider_key: string
  supported_types: string[]
  currency: string
}

/** Body of PUT /admin/invoices/config (invoiceBusinessConfigInput). */
export interface InvoiceBusinessConfig {
  enabled: boolean
  normal_enabled: boolean
  normal_tax_tiers: InvoiceTaxTier[]
  special_enabled: boolean
  special_tax_tiers: InvoiceTaxTier[]
  bonus_keep_percent: number
  channel_instance_ids: string[]
  exclusive_channels: boolean
  max_orders_per_application: number
  notice_markdown: string
}

/** Body of PUT /admin/invoices/config/storage (invoiceStorageConfigInput). */
export interface InvoiceStorageConfigInput {
  storage_source: InvoiceStorageSource
  storage_bucket: string
  storage_prefix: string
  storage_endpoint: string
  region: string
  /** Empty keeps the saved credential. */
  access_key_id: string
  /** Empty keeps the saved credential. */
  secret_access_key: string
  force_path_style: boolean
  file_retention_days: number
}

/** Redacted PaymentInvoiceConfig returned by the config endpoints. */
export interface InvoiceConfig extends InvoiceBusinessConfig {
  storage_source: InvoiceStorageSource
  storage_bucket: string
  storage_prefix: string
  storage_endpoint: string
  region: string
  force_path_style: boolean
  file_retention_days: number
  access_key_id_configured?: boolean
  secret_access_key_configured?: boolean
}

export interface InvoiceAdminConfig extends InvoiceConfig {
  eligible_channels: InvoiceEligibleChannel[]
}

export interface InvoiceTitleFields {
  title_type: InvoiceTitleType
  title_name: string
  tax_id: string
  receiver_email: string
  company_address: string
  company_phone: string
  bank_name: string
  bank_account: string
}

export interface InvoiceFileInfo {
  file_name?: string
  file_content_type?: string
  file_size?: number
  file_uploaded_at?: string
  file_expires_at?: string
}

export interface InvoiceApplicationOrder {
  order_id: number
  out_trade_no: string
  order_type: InvoiceOrderType
  invoice_type: InvoiceType
  tax_rate: number
  match_base_cny: number
  tax_deduct_usd: number
  tax_surcharge_cny: number
  invoice_amount_cny: number
  bonus_keep_percent: number
  pay_amount: number
  payment_type: string
  provider_name?: string
  paid_at: string | null
  created_at: string
  is_active: boolean
}

export interface InvoiceApplication extends InvoiceTitleFields, InvoiceFileInfo {
  id: number
  application_no: string
  user_id: number
  user_email: string
  invoice_type: InvoiceType
  total_amount_cny: number
  order_count: number
  status: InvoiceApplicationStatus
  invoice_number: string
  file_expired: boolean
  external_url?: string
  has_external_url: boolean
  revision_reason: string
  cancel_reason: string
  admin_remark?: string
  processed_by?: number
  processed_at: string | null
  issued_at: string | null
  red_flushed_at: string | null
  created_at: string
  updated_at: string
  orders?: InvoiceApplicationOrder[]
}

export interface InvoiceApplicationQuery {
  page: number
  page_size: number
  status?: string
  invoice_type?: string
  user_email?: string
  application_no?: string
  title_keyword?: string
}

export interface InvoiceApplicationList {
  items: InvoiceApplication[]
  total: number
  page: number
  page_size: number
  pages: number
  status_counts: Partial<Record<InvoiceApplicationStatus, number>>
}

export interface InvoiceIssueInput {
  invoice_number: string
  /** Empty clears the saved link. */
  external_url: string
  admin_remark: string
}

export interface InvoiceDownload {
  url: string
  expires_at?: string
}

const basePath = '/admin/invoices'
const applicationPath = (id: number) => `${basePath}/applications/${encodeURIComponent(String(id))}`

// Storage checks reach an external S3/R2 endpoint, and uploads carry up to 20 MiB.
const STORAGE_TIMEOUT_MS = 60000
const UPLOAD_TIMEOUT_MS = 180000

function dropEmptyParams(query: InvoiceApplicationQuery): Record<string, string | number> {
  const params: Record<string, string | number> = { page: query.page, page_size: query.page_size }
  for (const key of ['status', 'invoice_type', 'user_email', 'application_no', 'title_keyword'] as const) {
    const value = query[key]?.trim()
    if (value) params[key] = value
  }
  return params
}

export const adminInvoicesAPI = {
  async getConfig(): Promise<InvoiceAdminConfig> {
    const { data } = await apiClient.get<InvoiceAdminConfig>(`${basePath}/config`)
    return data
  },

  async updateConfig(input: InvoiceBusinessConfig): Promise<InvoiceConfig> {
    const { data } = await apiClient.put<InvoiceConfig>(`${basePath}/config`, input)
    return data
  },

  /** Requires step-up verification; wrap the call in useStepUp().run(). */
  async updateStorageConfig(input: InvoiceStorageConfigInput): Promise<InvoiceConfig> {
    const { data } = await apiClient.put<InvoiceConfig>(`${basePath}/config/storage`, input, {
      timeout: STORAGE_TIMEOUT_MS
    })
    return data
  },

  /**
   * Requires step-up verification. Without input the saved settings are tested;
   * blank custom credentials fall back to the saved ones.
   */
  async testStorage(input?: InvoiceStorageConfigInput): Promise<{ success: boolean }> {
    const { data } = await apiClient.post<{ success: boolean }>(`${basePath}/config/test-storage`, input, {
      timeout: STORAGE_TIMEOUT_MS
    })
    return data
  },

  async listApplications(query: InvoiceApplicationQuery): Promise<InvoiceApplicationList> {
    const { data } = await apiClient.get<InvoiceApplicationList>(`${basePath}/applications`, {
      params: dropEmptyParams(query)
    })
    return data
  },

  async getApplication(id: number): Promise<InvoiceApplication> {
    const { data } = await apiClient.get<InvoiceApplication>(applicationPath(id))
    return data
  },

  async accept(id: number): Promise<InvoiceApplication> {
    const { data } = await apiClient.post<InvoiceApplication>(`${applicationPath(id)}/accept`)
    return data
  },

  async requestRevision(id: number, reason: string): Promise<InvoiceApplication> {
    const { data } = await apiClient.post<InvoiceApplication>(`${applicationPath(id)}/request-revision`, { reason })
    return data
  },

  async issue(id: number, input: InvoiceIssueInput): Promise<InvoiceApplication> {
    const { data } = await apiClient.post<InvoiceApplication>(`${applicationPath(id)}/issue`, input)
    return data
  },

  async cancel(id: number, reason: string): Promise<InvoiceApplication> {
    const { data } = await apiClient.post<InvoiceApplication>(`${applicationPath(id)}/cancel`, { reason })
    return data
  },

  async redFlush(id: number, reason: string): Promise<InvoiceApplication> {
    const { data } = await apiClient.post<InvoiceApplication>(`${applicationPath(id)}/red-flush`, { reason })
    return data
  },

  /** The backend accepts exactly one multipart part named "file". */
  async uploadFile(id: number, file: File, onProgress?: (percent: number) => void): Promise<InvoiceFileInfo> {
    const form = new FormData()
    form.append('file', file)
    const { data } = await apiClient.post<InvoiceFileInfo>(`${applicationPath(id)}/file`, form, {
      headers: { 'Content-Type': 'multipart/form-data' },
      timeout: UPLOAD_TIMEOUT_MS,
      onUploadProgress: (event) => {
        if (onProgress && event.total) onProgress(Math.min(100, Math.round((event.loaded / event.total) * 100)))
      }
    })
    return data
  },

  async getDownload(id: number): Promise<InvoiceDownload> {
    const { data } = await apiClient.get<InvoiceDownload>(`${applicationPath(id)}/download`)
    return data
  }
}

export default adminInvoicesAPI
