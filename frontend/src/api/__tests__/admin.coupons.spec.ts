import { beforeEach, describe, expect, it, vi } from 'vitest'
import { adminCouponsAPI } from '../admin/coupons'

const { get, put, post } = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get, put, post } }))

const base = '/admin/payment/coupons'

describe('admin coupons API', () => {
  beforeEach(() => vi.clearAllMocks())

  it('sends list filters and updates template status', async () => {
    const params = { page: 2, page_size: 20, status: 'active', scope: 'subscription', keyword: 'spring' } as const
    const { signal } = new AbortController()

    await adminCouponsAPI.listTemplates(params, signal)
    await adminCouponsAPI.setTemplateStatus(7, 'disabled')

    expect(get).toHaveBeenCalledWith(base, { params, signal })
    expect(post).toHaveBeenCalledWith(`${base}/7/status`, { status: 'disabled' })
  })

  it('preserves the public gift message on preview and issuance and uses distinct revoke endpoints', async () => {
    const input = { target_type: 'specific_users', user_ids: [12], identifiers: ['14'], grant_note: 'Thank you', remark: 'Campaign A' } as const
    const payload = { ...input, user_ids: [...input.user_ids], identifiers: [...input.identifiers] }

    await adminCouponsAPI.previewIssue(7, payload)
    await adminCouponsAPI.issue(7, payload)
    await adminCouponsAPI.revokeBatch(9, { reason: 'Duplicate batch' })
    await adminCouponsAPI.revokeGrant(12, { reason: 'Duplicate grant' })

    expect(post.mock.calls).toEqual([
      [`${base}/7/issue/preview`, payload],
      [`${base}/7/issue`, payload],
      [`${base}/batches/9/revoke`, { reason: 'Duplicate batch' }],
      [`${base}/grants/12/revoke`, { reason: 'Duplicate grant' }]
    ])
  })

  it('lists issue candidates with pagination, filters, and an abort signal', async () => {
    const params = { page: 2, page_size: 20, role: 'admin', eligible_only: false } as const
    const { signal } = new AbortController()

    await adminCouponsAPI.listIssueCandidates(7, params, signal)

    expect(get).toHaveBeenCalledWith(`${base}/7/issue/candidates`, { params, signal })
  })
})
