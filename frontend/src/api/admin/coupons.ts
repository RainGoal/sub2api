import { apiClient } from '../client'
import type { BasePaginationResponse } from '@/types'

export type CouponScope = 'subscription' | 'balance' | 'all'
export type CouponCurrency = 'CNY' | 'USD' | 'ANY'
export type CouponDiscountType = 'percent' | 'fixed_amount'
export type CouponValidityType = 'fixed_range' | 'relative_days'
export type CouponTemplateStatus = 'active' | 'disabled'
export type CouponIssueTarget = 'specific_users' | 'all_active_users' | 'filtered_users'
export type CouponGrantStatus = 'available' | 'locked' | 'used' | 'expired' | 'revoked'

export interface CouponTemplateInput {
  code: string
  name: string
  description: string
  scope: CouponScope
  plan_ids: number[] | null
  discount_type: CouponDiscountType
  discount_value: number
  max_discount_amount: number | null
  min_order_amount: number
  currency: CouponCurrency
  stack_with_recharge_bonus: boolean
  stack_with_invoice: boolean
  validity_type: CouponValidityType
  valid_from: string | null
  valid_until: string | null
  valid_days: number | null
  max_per_user: number
  status: CouponTemplateStatus
}

interface CouponStats {
  issued_count: number
  available_count: number
  locked_count: number
  used_count: number
  revoked_count: number
  total_discount_by_currency: Record<string, number>
}

export interface AdminCouponTemplate extends CouponTemplateInput, CouponStats {
  id: number
  has_order_history?: boolean
  unexpired_available_count?: number
  plan_names: string[]
  created_by: number | null
  created_at: string
  updated_at: string
}

interface DeleteCouponTemplateInput {
  revoke_available?: boolean
  reason?: string
}

interface DeleteCouponTemplateResult {
  id: number
  mode: 'hard' | 'soft'
  revoked_count: number
}

export interface CouponSummary extends CouponStats {
  active_template_count: number
}

interface PageParams {
  page?: number
  page_size?: number
}

export interface CouponTemplateFilter extends PageParams {
  status?: CouponTemplateStatus | ''
  scope?: CouponScope | ''
  keyword?: string
}

export interface CouponIssueUserFilter {
  keyword?: string
  role?: 'user' | 'admin'
  subscription_status?: 'active' | 'none'
  subscription_group_id?: number
  has_recharged?: boolean
  min_total_recharged?: number
  min_balance?: number
  registered_after?: string
  registered_before?: string
  active_within_days?: number
  eligible_only?: boolean
}

export type CouponIssueCandidateParams = PageParams & CouponIssueUserFilter

export interface CouponIssueCandidate {
  id: number
  email: string
  username: string
  role: 'user' | 'admin'
  notes: string
  balance: number
  total_recharged: number
  created_at: string
  last_active_at: string | null
  active_subscription_groups: string[]
  holdings: number
  max_per_user: number
  eligible: boolean
}

export interface CouponIssueInput {
  target_type: CouponIssueTarget
  user_ids?: number[]
  identifiers?: string[]
  filter?: CouponIssueUserFilter
  exclude_user_ids?: number[]
  exclude_identifiers?: string[]
  grant_note?: string
  remark?: string
}

export interface CouponIssuePreview {
  requested_count: number
  issued_count: number
  skipped_count: number
  inactive_count: number
  max_per_user_count: number
  missing_identifiers: string[] | null
  excluded_count: number
  missing_exclude_identifiers: string[] | null
}

export interface CouponIssueResult extends CouponIssuePreview {
  batch_id: number
}

export interface CouponIssueBatch {
  id: number
  template_id: number
  target_type: CouponIssueTarget
  requested_count: number
  issued_count: number
  skipped_count: number
  grant_note: string
  remark: string
  issued_by: number
  revoked_count: number
  revoked_by: number | null
  revoked_at: string | null
  created_at: string
}

export interface CouponGrant {
  id: number
  issue_batch_id: number | null
  user_id: number
  user_email?: string
  status: CouponGrantStatus
  grant_note: string
  starts_at: string
  expires_at: string | null
  notified_at: string | null
  locked_order_id: number | null
  used_order_id: number | null
  used_out_trade_no?: string
  used_currency?: string
  used_discount_amount: number
  discount_amount: number
  used_at: string | null
  revoked_at: string | null
  revoke_reason: string
  created_at: string
}

export interface CouponGrantFilter extends PageParams {
  status?: CouponGrantStatus | ''
  user_id?: number
  user_email?: string
  keyword?: string
  batch_id?: number
}

const base = '/admin/payment/coupons'

export const adminCouponsAPI = {
  listTemplates(params?: CouponTemplateFilter, signal?: AbortSignal) {
    return apiClient.get<BasePaginationResponse<AdminCouponTemplate> & { summary: CouponSummary }>(base, { params, signal })
  },
  createTemplate(data: CouponTemplateInput) {
    return apiClient.post<AdminCouponTemplate>(base, data)
  },
  getTemplate(id: number) {
    return apiClient.get<AdminCouponTemplate>(`${base}/${id}`)
  },
  updateTemplate(id: number, data: CouponTemplateInput) {
    return apiClient.put<AdminCouponTemplate>(`${base}/${id}`, data)
  },
  deleteTemplate(id: number, data?: DeleteCouponTemplateInput) {
    return apiClient.delete<DeleteCouponTemplateResult>(`${base}/${id}`, { data })
  },
  setTemplateStatus(id: number, status: CouponTemplateStatus) {
    return apiClient.post<AdminCouponTemplate>(`${base}/${id}/status`, { status })
  },
  listIssueCandidates(id: number, params?: CouponIssueCandidateParams, signal?: AbortSignal) {
    return apiClient.get<BasePaginationResponse<CouponIssueCandidate>>(`${base}/${id}/issue/candidates`, { params, signal })
  },
  previewIssue(id: number, data: CouponIssueInput) {
    return apiClient.post<CouponIssuePreview>(`${base}/${id}/issue/preview`, data)
  },
  issue(id: number, data: CouponIssueInput) {
    return apiClient.post<CouponIssueResult>(`${base}/${id}/issue`, data)
  },
  listBatches(id: number, params?: PageParams) {
    return apiClient.get<BasePaginationResponse<CouponIssueBatch>>(`${base}/${id}/batches`, { params })
  },
  revokeBatch(id: number, data: { reason: string }) {
    return apiClient.post<CouponIssueBatch>(`${base}/batches/${id}/revoke`, data)
  },
  listGrants(id: number, params?: CouponGrantFilter) {
    return apiClient.get<BasePaginationResponse<CouponGrant>>(`${base}/${id}/grants`, { params })
  },
  revokeGrant(id: number, data: { reason: string }) {
    return apiClient.post<{ id: number; status: 'revoked' }>(`${base}/grants/${id}/revoke`, data)
  }
}

export default adminCouponsAPI
