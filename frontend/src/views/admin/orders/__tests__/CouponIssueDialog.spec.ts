import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import type { AdminCouponTemplate, CouponIssueCandidate, CouponIssuePreview } from '@/api/admin/coupons'
import CouponIssueDialog from '../CouponIssueDialog.vue'

const { previewIssue, issue, listIssueCandidates, getGroups, showSuccess } = vi.hoisted(() => ({
  previewIssue: vi.fn(),
  issue: vi.fn(),
  listIssueCandidates: vi.fn(),
  getGroups: vi.fn(),
  showSuccess: vi.fn(),
}))

vi.mock('@/api/admin/coupons', () => ({ adminCouponsAPI: { previewIssue, issue, listIssueCandidates } }))
vi.mock('@/api/admin/groups', () => ({ getAllIncludingInactive: getGroups }))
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
  excluded_count: 0,
  missing_exclude_identifiers: [],
}

const user = (id: number, email: string, eligible = true): CouponIssueCandidate => ({
  id, email, eligible,
  username: 'Regular',
  role: 'user',
  notes: '',
  balance: 12.5,
  total_recharged: 24.5,
  created_at: '2026-11-07T12:00:00Z',
  last_active_at: '2026-12-06T12:00:00Z',
  active_subscription_groups: ['Pro'],
  holdings: eligible ? 0 : 2,
  max_per_user: 2,
})

const one = user(12, 'one@example.com')
const two = user(13, 'two@example.com')
const capped = user(14, 'capped@example.com', false)
const candidatePage = (items: CouponIssueCandidate[], page = 1, total = items.length) => ({
  data: { items, page, total, page_size: 20, pages: Math.max(1, Math.ceil(total / 20)) },
})

const wrappers: Array<ReturnType<typeof renderDialog>> = []
function renderDialog() {
  return mount(CouponIssueDialog, {
    props: { open: true, template },
    global: { stubs: {
      BaseDialog: { props: ['show'], template: '<div v-if="show" role="dialog"><slot /><slot name="footer" /></div>' },
    } },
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
    row: (email: string) => wrapper.get<HTMLInputElement>(`input[aria-label="admin.coupons.issue.picker.selectUser ${email}"]`),
    pasteExclusions: () => wrapper.get('textarea:not([id])'),
    label: (key: string) => wrapper.findAll('label').find(label => label.text().includes(`admin.coupons.issue.picker.${key}`))!,
  }
}

describe('CouponIssueDialog', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    previewIssue.mockResolvedValue({ data: result })
    issue.mockResolvedValue({ data: { ...result, batch_id: 63 } })
    getGroups.mockResolvedValue([{ id: 9, name: 'Pro', subscription_type: 'subscription' }])
    listIssueCandidates.mockResolvedValue(candidatePage([one]))
  })

  afterEach(() => {
    wrappers.splice(0).forEach(wrapper => wrapper.unmount())
    vi.useRealTimers()
  })

  it('combines selected users, pasted identifiers, a gift message and an internal note in both requests', async () => {
    vi.useFakeTimers()
    const { wrapper, identifiers, note, button, previewButton, issueButton, row } = openDialog()
    expect(previewButton().element.disabled).toBe(true)
    expect(issueButton().element.disabled).toBe(true)
    await wrapper.get('input[type="search"]').setValue('example.com')
    await vi.advanceTimersByTimeAsync(249)
    expect(listIssueCandidates).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1)
    expect(listIssueCandidates).toHaveBeenCalledWith(template.id, expect.objectContaining({ keyword: 'example.com', eligible_only: true }), expect.any(AbortSignal))
    await row(one.email).setValue(true)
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
    expect(wrapper.findAll('dd').map(value => value.text())).toEqual(['5', '1', '1', '2'])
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
    const { wrapper, note, identifiers, button, previewButton, issueButton, pasteExclusions } = openDialog()
    await identifiers().setValue('draft@example.com')
    await button('admin.coupons.issue.targets.all_active_users').trigger('click')
    await pasteExclusions().setValue('exclude@example.com')
    expect(previewButton().element.disabled).toBe(true)
    await button('admin.coupons.issue.picker.addExclusions').trigger('click')
    await previewButton().trigger('click')
    await flushPromises()
    await note().setValue('Hello everyone')
    expect(issueButton().element.disabled).toBe(true)
    await previewButton().trigger('click')
    await flushPromises()
    const expectedPayload = {
      target_type: 'all_active_users', grant_note: 'Hello everyone', remark: '', exclude_identifiers: ['exclude@example.com'],
    }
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

  it('selects across pages and sends the same composed filters when selecting every result', async () => {
    vi.useFakeTimers()
    listIssueCandidates.mockImplementation(async (_id, params) =>
      candidatePage(params.page === 1 ? [one, capped] : [two], params.page, 21))
    const { wrapper, label, row, button, previewButton } = openDialog()
    await vi.advanceTimersByTimeAsync(1)

    await label('role').get('select').setValue('user')
    await label('subscription').get('select').setValue('active')
    await label('group').get('select').setValue('9')
    await label('recharge').get('select').setValue('yes')
    await label('minRecharged').get('input').setValue('12.5')
    await label('minBalance').get('input').setValue('1')
    await label('active').get('select').setValue('30')
    await label('registeredAfter').get('input').setValue('2026-11-01')
    await label('registeredBefore').get('input').setValue('2026-11-30')
    await label('eligibleOnly').get('input').setValue(false)
    await wrapper.get('input[type="search"]').setValue('example.com')
    await vi.advanceTimersByTimeAsync(250)
    const filter = {
      keyword: 'example.com', role: 'user', subscription_status: 'active', subscription_group_id: 9,
      has_recharged: true, min_total_recharged: 12.5, min_balance: 1, active_within_days: 30,
      registered_after: new Date('2026-11-01T00:00:00').toISOString(),
      registered_before: new Date('2026-11-30T23:59:59.999').toISOString().replace('.999Z', '.999999Z'),
      eligible_only: false,
    }
    expect(listIssueCandidates).toHaveBeenLastCalledWith(template.id, { ...filter, page: 1, page_size: 20 }, expect.any(AbortSignal))
    expect(row(capped.email).element.disabled).toBe(true)
    await wrapper.get('input[aria-label="admin.coupons.issue.picker.selectPage"]').setValue(true)
    await wrapper.get('button[aria-label="pagination.goToPage 2"]').trigger('click')
    await vi.advanceTimersByTimeAsync(1)
    await row(two.email).setValue(true)
    await previewButton().trigger('click')
    await flushPromises()
    expect(previewIssue).toHaveBeenLastCalledWith(template.id, {
      target_type: 'specific_users', grant_note: '', remark: '', user_ids: [one.id, two.id], identifiers: [],
    })

    await button('admin.coupons.issue.picker.selectAll 21').trigger('click')
    await previewButton().trigger('click')
    await flushPromises()
    expect(previewIssue).toHaveBeenLastCalledWith(template.id, { target_type: 'filtered_users', filter, grant_note: '', remark: '' })

    await button('admin.coupons.issue.picker.exitAll').trigger('click')
    expect(row(two.email).element.checked).toBe(true)
    await button('admin.coupons.issue.picker.reset').trigger('click')
    await vi.advanceTimersByTimeAsync(250)
    expect(listIssueCandidates).toHaveBeenLastCalledWith(template.id, expect.objectContaining({ eligible_only: true, page: 1 }), expect.any(AbortSignal))
    expect(row(one.email).element.checked).toBe(true)
  })

  it('combines row exclusions and pasted exclusions, checks unresolved accounts, and requires confirmation', async () => {
    vi.useFakeTimers()
    listIssueCandidates.mockResolvedValue(candidatePage([one, two]))
    const { wrapper, row, button, previewButton, issueButton, pasteExclusions } = openDialog()
    await vi.advanceTimersByTimeAsync(1)
    await button('admin.coupons.issue.picker.selectAll 2').trigger('click')
    expect(row(one.email).element.checked).toBe(true)
    await row(one.email).setValue(false)
    await pasteExclusions().setValue('0033, protected@example.com\nmissing@example.com, 0033')
    await button('admin.coupons.issue.picker.addExclusions').trigger('click')
    previewIssue.mockResolvedValueOnce({ data: {
      ...result, requested_count: 6, excluded_count: 3, issued_count: 2,
      missing_identifiers: [], missing_exclude_identifiers: ['missing@example.com'],
    } })
    await previewButton().trigger('click')
    await flushPromises()
    expect(previewIssue).toHaveBeenLastCalledWith(template.id, expect.objectContaining({
      target_type: 'filtered_users',
      filter: expect.objectContaining({ eligible_only: true }),
      exclude_user_ids: [one.id],
      exclude_identifiers: ['0033', 'protected@example.com', 'missing@example.com'],
    }))
    const stats = Object.fromEntries(wrapper.findAll('dl > div').map(stat => [stat.get('dt').text(), stat.get('dd').text()]))
    expect(stats['admin.coupons.issue.stats.excluded']).toBe('3')
    expect(wrapper.get('[role="alert"]').text()).toContain('missing@example.com')
    expect(issueButton().element.disabled).toBe(true)

    await wrapper.get('button[aria-label="admin.coupons.issue.picker.restore missing@example.com"]').trigger('click')
    await row(one.email).setValue(true)
    const expected = expect.objectContaining({
      target_type: 'filtered_users', exclude_identifiers: ['0033', 'protected@example.com'],
    })
    previewIssue.mockResolvedValueOnce({ data: { ...result, excluded_count: 2, missing_identifiers: [] } })
    await previewButton().trigger('click')
    await flushPromises()
    expect(previewIssue).toHaveBeenLastCalledWith(template.id, expected)
    expect(previewIssue.mock.lastCall?.[1]).not.toHaveProperty('exclude_user_ids')

    await issueButton().trigger('click')
    expect(wrapper.text()).toContain('admin.coupons.issue.confirmAllMessage 2 2')
    expect(issue).not.toHaveBeenCalled()
    await button('admin.coupons.issue.confirmAll').trigger('click')
    await flushPromises()
    expect(issue).toHaveBeenCalledTimes(1)
    expect(issue).toHaveBeenCalledWith(template.id, expected)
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
