import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import type { AdminCouponTemplate, CouponIssuePreview } from '@/api/admin/coupons'
import CouponIssueDialog from '../CouponIssueDialog.vue'

const { previewIssue, issue, searchUsers, showSuccess } = vi.hoisted(() => ({
  previewIssue: vi.fn(),
  issue: vi.fn(),
  searchUsers: vi.fn(),
  showSuccess: vi.fn(),
}))

vi.mock('@/api/admin/coupons', () => ({ adminCouponsAPI: { previewIssue, issue } }))
vi.mock('@/api/admin/usage', () => ({ searchUsers }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({
    locale: ref('en'),
    t: (key: string, values?: Record<string, unknown>) => values
      ? `${key} ${Object.values(values).join(' ')}`
      : key,
  }),
}))

const template: AdminCouponTemplate = {
  id: 5,
  code: 'LOYALTY',
  name: 'Loyalty coupon',
  description: '',
  scope: 'subscription',
  plan_ids: [8],
  plan_names: ['Pro'],
  discount_type: 'percent',
  discount_value: 20,
  max_discount_amount: 50,
  min_order_amount: 30,
  currency: 'CNY',
  stack_with_recharge_bonus: false,
  stack_with_invoice: true,
  validity_type: 'relative_days',
  valid_from: null,
  valid_until: null,
  valid_days: 15,
  max_per_user: 2,
  status: 'active',
  issued_count: 0,
  available_count: 0,
  locked_count: 0,
  used_count: 0,
  revoked_count: 0,
  total_discount_by_currency: {},
  created_by: 1,
  created_at: '2026-12-07T12:00:00Z',
  updated_at: '2026-12-07T12:00:00Z',
}

const result: CouponIssuePreview = {
  requested_count: 5,
  issued_count: 2,
  skipped_count: 3,
  inactive_count: 1,
  max_per_user_count: 1,
  missing_identifiers: ['missing@example.com'],
}

const wrappers: Array<ReturnType<typeof renderDialog>> = []
function renderDialog() {
  return mount(CouponIssueDialog, {
    props: { open: true, template },
    global: { stubs: { teleport: true } },
  })
}

function openDialog() {
  const wrapper = renderDialog()
  wrappers.push(wrapper)
  const button = (key: string) => {
    const match = wrapper.findAll('button').find(candidate => candidate.text() === key)
    if (!match) throw new Error(`Could not find button ${key}`)
    return match
  }
  return {
    wrapper,
    previewButton: () => button('admin.coupons.issue.preview'),
    issueButton: () => button('admin.coupons.issue.submit'),
    button,
    note: () => wrapper.get('textarea[id$="-note"]'),
    identifiers: () => wrapper.get('textarea[id$="-identifiers"]'),
  }
}

describe('CouponIssueDialog', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    previewIssue.mockResolvedValue({ data: result })
    issue.mockResolvedValue({ data: { ...result, batch_id: 63 } })
  })

  afterEach(() => {
    wrappers.splice(0).forEach(wrapper => wrapper.unmount())
    vi.useRealTimers()
  })

  it('combines selected users, pasted identifiers, a gift message and an internal note in both requests', async () => {
    vi.useFakeTimers()
    searchUsers.mockResolvedValue([
      { id: 12, email: 'one@example.com', deleted: false },
      { id: 13, email: 'deleted@example.com', deleted: true },
    ])
    const { wrapper, identifiers, note, button, previewButton, issueButton } = openDialog()
    expect(previewButton().element.disabled).toBe(true)
    expect(issueButton().element.disabled).toBe(true)
    await wrapper.get('input[type="search"]').setValue('example.com')
    await vi.advanceTimersByTimeAsync(250)
    expect(searchUsers).toHaveBeenCalledWith('example.com')
    expect(wrapper.text()).not.toContain('deleted@example.com')
    const user = wrapper.findAll('button').find(candidate => candidate.text().includes('one@example.com'))
    expect(user).toBeDefined()
    await user!.trigger('click')
    await identifiers().setValue('12, missing@example.com\r\n9007199254740993，12')
    await button('admin.coupons.issue.examples.thanks.label').trigger('click')
    expect(wrapper.get('section').text()).toContain('admin.coupons.issue.examples.thanks.note')
    await note().setValue('  Thanks! 🎁  ')
    await wrapper.get('textarea[id$="-remark"]').setValue('Internal CRM ticket')
    expect(wrapper.get('section').text()).toContain('Thanks! 🎁')
    expect(wrapper.get('section').text()).not.toContain('Internal CRM ticket')

    await previewButton().trigger('click')
    await flushPromises()
    const expectedPayload = {
      target_type: 'specific_users',
      user_ids: [12],
      identifiers: ['12', 'missing@example.com', '9007199254740993'],
      grant_note: 'Thanks! 🎁',
      remark: 'Internal CRM ticket',
    }
    expect(previewIssue).toHaveBeenCalledWith(template.id, expectedPayload)
    expect(wrapper.findAll('dd').map(value => value.text())).toEqual(['5', '2', '1', '1'])
    expect(wrapper.text()).toContain('missing@example.com')

    await issueButton().trigger('click')
    await flushPromises()
    expect(issue).toHaveBeenCalledTimes(1)
    expect(issue).toHaveBeenCalledWith(template.id, expectedPayload)
    expect(showSuccess).toHaveBeenCalledWith('admin.coupons.issue.success 2 3')
    expect(wrapper.emitted('issued')).toEqual([[{ ...result, batch_id: 63 }]])
    expect(wrapper.emitted('close')).toHaveLength(1)
  })

  it('invalidates a preview when the gift message changes and guards all-active issuance behind a second confirmation', async () => {
    const { wrapper, note, identifiers, button, previewButton, issueButton } = openDialog()
    await identifiers().setValue('draft@example.com')
    await button('admin.coupons.issue.targets.all_active_users').trigger('click')
    await previewButton().trigger('click')
    await flushPromises()
    await note().setValue('Hello everyone')
    expect(issueButton().element.disabled).toBe(true)
    await previewButton().trigger('click')
    await flushPromises()
    const expectedPayload = { target_type: 'all_active_users', grant_note: 'Hello everyone', remark: '' }
    expect(previewIssue).toHaveBeenLastCalledWith(template.id, expectedPayload)

    await issueButton().trigger('click')
    expect(issue).not.toHaveBeenCalled()
    const confirm = button('admin.coupons.issue.confirmAll')
    await confirm.trigger('click')
    await confirm.trigger('click')
    await flushPromises()
    expect(issue).toHaveBeenCalledTimes(1)
    expect(issue).toHaveBeenCalledWith(template.id, expectedPayload)
    expect(wrapper.emitted('issued')).toHaveLength(1)
  })

  it('counts Unicode characters like the server and leaves issuance unavailable for empty or forbidden previews', async () => {
    const { wrapper, note, identifiers, previewButton, issueButton } = openDialog()
    await identifiers().setValue('12')
    await note().setValue('🎁'.repeat(201))
    expect(note().attributes('aria-invalid')).toBe('true')
    expect(previewButton().element.disabled).toBe(true)
    await note().setValue('🎁'.repeat(200))
    expect(note().attributes('aria-invalid')).toBe('false')

    previewIssue.mockResolvedValueOnce({ data: { ...result, issued_count: 0, missing_identifiers: null } })
    await previewButton().trigger('click')
    await flushPromises()
    expect(issueButton().element.disabled).toBe(true)
    expect(wrapper.text()).toContain('admin.coupons.issue.noneEligible')

    previewIssue.mockRejectedValueOnce({ status: 403 })
    await previewButton().trigger('click')
    await flushPromises()
    expect(issueButton().element.disabled).toBe(true)
    expect(wrapper.get('[role="alert"]').text()).toBe('admin.coupons.forbidden')
  })
})
