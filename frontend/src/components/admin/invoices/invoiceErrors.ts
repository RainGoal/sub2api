import { extractApiErrorCode, extractApiErrorMetadata, extractI18nErrorMessage } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'

type Translate = (key: string, params?: Record<string, unknown>) => string

export function isInvoiceForbiddenError(err: unknown): boolean {
  return (err as { status?: number } | null)?.status === 403
}

export interface InvoiceRefundBlock {
  applicationId: number | null
  applicationNo: string
  invoiceStatus: string
}

/** Refunds are rejected with INVOICE_REFUND_BLOCKED while an invoice holds the order. */
export function parseInvoiceRefundBlock(err: unknown): InvoiceRefundBlock | null {
  if (extractApiErrorCode(err) !== 'INVOICE_REFUND_BLOCKED') return null
  const metadata = extractApiErrorMetadata(err) ?? {}
  const id = Number(metadata.application_id)
  return {
    applicationId: Number.isInteger(id) && id > 0 ? id : null,
    applicationNo: String(metadata.application_no ?? ''),
    invoiceStatus: String(metadata.invoice_status ?? '')
  }
}

function translateOr(t: Translate, key: string, fallback: string): string {
  const value = t(key)
  return value === key ? fallback : value
}

/**
 * Localize an admin invoice API error. Reasons map to admin.invoices.errors.*;
 * INVALID_INVOICE_CONFIG names the rejected field through its metadata.
 */
export function invoiceErrorMessage(err: unknown, t: Translate, fallback: string): string {
  if (isInvoiceForbiddenError(err)) return t('admin.invoices.errors.forbidden')
  const code = extractApiErrorCode(err)
  const metadata = extractApiErrorMetadata(err) ?? {}
  if (code === 'INVALID_INVOICE_CONFIG') {
    const field = String(metadata.field ?? '')
    const label = field ? translateOr(t, `admin.invoices.fields.${field}`, field) : t('admin.invoices.fields.unknown')
    return t('admin.invoices.errors.INVALID_INVOICE_CONFIG', { field: label })
  }
  if (code === 'INVOICE_FILE_EXPIRED') {
    const date = formatDateTime(String(metadata.file_expires_at ?? ''))
    return date ? t('admin.invoices.errors.fileExpiredAt', { date }) : t('admin.invoices.errors.INVOICE_FILE_EXPIRED')
  }
  return extractI18nErrorMessage(err, t, 'admin.invoices.errors', fallback)
}
