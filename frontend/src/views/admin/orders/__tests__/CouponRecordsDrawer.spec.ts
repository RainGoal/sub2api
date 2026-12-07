import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { AdminCouponTemplate, CouponIssueBatch } from '@/api/admin/coupons'
import CouponRecordsDrawer from '../CouponRecordsDrawer.vue'

const { listBatches, listGrants, revokeBatch, revokeGrant, showSuccess } = vi.hoisted(() => ({
  listBatches: vi.fn(), listGrants: vi.fn(), revokeBatch: vi.fn(), revokeGrant: vi.fn(), showSuccess: vi.fn()
}))

vi.mock('@/api/admin/coupons', () => ({ adminCouponsAPI: { listBatches, listGrants, revokeBatch, revokeGrant } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess }) }))
vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key })
}))

const template: AdminCouponTemplate = {
  id: 12, name: 'Example', code: 'EXAMPLE', description: '', scope: 'all', plan_ids: [], plan_names: [],
  discount_type: 'percent', discount_value: 20, max_discount_amount: null, min_order_amount: 0,
  currency: 'ANY', stack_with_recharge_bonus: false, stack_with_invoice: true,
  validity_type: 'relative_days', valid_from: null, valid_until: null, valid_days: 10, max_per_user: 1,
  status: 'active', issued_count: 2, available_count: 1, locked_count: 0, used_count: 1,
  revoked_count: 0, total_discount_by_currency: {}, created_by: 1, created_at: '', updated_at: ''
}

const batch: CouponIssueBatch = {
  id: 23, template_id: 12, target_type: 'filtered_users', requested_count: 3,
  issued_count: 2, skipped_count: 1, grant_note: 'Thanks for your support!', remark: 'December campaign',
  issued_by: 1, revoked_count: 0, revoked_by: null, revoked_at: null, created_at: '2026-12-07T02:00:00Z'
}

function renderDrawer() {
  return mount(CouponRecordsDrawer, {
    props: { open: true, template },
    global: {
      stubs: {
        BaseDialog: { props: ['show'], template: '<section v-if="show"><slot /><slot name="footer" /></section>' },
        DataTable: {
          props: ['data'],
          template: '<div><div v-for="row in data" :key="row.id"><slot name="cell-target_type" :row="row" /><slot name="cell-notes" :row="row" /><slot name="cell-actions" :row="row" /></div></div>'
        },
        Pagination: true
      }
    }
  })
}

describe('CouponRecordsDrawer', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    listBatches.mockResolvedValue({ data: { items: [batch], total: 1 } })
    listGrants.mockResolvedValue({ data: { items: [], total: 1 } })
    revokeBatch.mockResolvedValue({ data: { ...batch, revoked_count: 1 } })
  })

  it('checks for unused coupons and submits the trimmed reason once after confirmation', async () => {
    const wrapper = renderDrawer()
    await flushPromises()
    expect(wrapper.text()).toContain('Thanks for your support!')
    expect(wrapper.text()).toContain('admin.coupons.records.target.filtered_users')
    expect(wrapper.text()).toContain('December campaign')
    expect(listGrants).toHaveBeenCalledWith(12, { page: 1, page_size: 1, status: 'available', batch_id: 23 })

    await wrapper.get('[data-testid="coupon-revoke-batch-23"]').trigger('click')
    const reason = wrapper.get('[data-testid="coupon-revoke-reason"]')
    const confirm = wrapper.get('[data-testid="coupon-confirm-revoke"]')
    expect(confirm.attributes('disabled')).toBeDefined()
    expect(revokeBatch).not.toHaveBeenCalled()

    await reason.setValue('  Issued by mistake  ')
    expect(confirm.attributes('disabled')).toBeUndefined()
    const form = wrapper.get('form')
    await Promise.all([form.trigger('submit'), form.trigger('submit')])
    await flushPromises()
    expect(revokeBatch).toHaveBeenCalledTimes(1)
    expect(revokeBatch).toHaveBeenCalledWith(23, { reason: 'Issued by mistake' })
    expect(wrapper.emitted('changed')).toHaveLength(1)
    expect(listBatches).toHaveBeenCalledTimes(2)
  })

  it('offers no bulk revoke when the batch has no available grants', async () => {
    listGrants.mockResolvedValue({ data: { items: [], total: 0 } })
    const wrapper = renderDrawer()
    await flushPromises()

    expect(wrapper.find('[data-testid="coupon-revoke-batch-23"]').exists()).toBe(false)
  })

  it('shows a permission state when the batch list is forbidden', async () => {
    listBatches.mockRejectedValue({ status: 403 })
    const wrapper = renderDrawer()
    await flushPromises()

    expect(wrapper.get('[role="alert"]').text()).toContain('admin.coupons.records.forbidden')
    expect(listGrants).not.toHaveBeenCalled()
  })
})
