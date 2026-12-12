import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { iqTestsAPI, type IQQuarantine } from '@/api/admin/iqTests'
import messages from '@/i18n/locales/en/admin/iqTests'
import IQQuarantines from '../IQQuarantines.vue'

vi.mock('@/api/admin/iqTests', () => ({
  iqTestsAPI: { listQuarantines: vi.fn(), overrideAccount: vi.fn(), changeRetesting: vi.fn(), retest: vi.fn() }
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))

async function render(overrides: Partial<IQQuarantine> = {}) {
  const item = {
    id: 8, account_id: 15, schedulable: true, source_run_id: 211, status: 'active',
    created_at: '2026-01-01T10:00:00Z', recovery_passes: 2, consecutive_passes: 1,
    ...overrides
  } as IQQuarantine
  vi.mocked(iqTestsAPI.listQuarantines).mockResolvedValue({ items: [item], total: 1 })
  const wrapper = mount(IQQuarantines, {
    props: { accountId: 15 },
    global: {
      plugins: [createI18n({
        legacy: false, locale: 'en', messages: { en: { admin: messages,
          common: { all: 'All', status: 'Status', search: 'Search', reset: 'Reset', refresh: 'Refresh', loading: 'Loading' } } }
      })]
    }
  })
  await flushPromises()
  const button = (text: string) => wrapper.findAll('article button').find(node => node.text().includes(text))!
  return { wrapper, button }
}

describe('IQ quarantine controls', () => {
  beforeEach(() => vi.resetAllMocks())

  it('releases all IQ restrictions in one action while respecting manual stop', async () => {
    const { button, wrapper } = await render({ schedulable: false, mail_status: 'unknown' })
    expect(iqTestsAPI.listQuarantines).toHaveBeenCalledWith({ account_id: 15, page: 1, page_size: 20 })
    expect(wrapper.text()).toContain('This account will remain unavailable')
    expect(wrapper.text()).toContain('Email delivery needs verification')
    expect(wrapper.text()).not.toContain('Resend')
    expect(button('Retest now').attributes('disabled')).toBeDefined()
    expect(wrapper.text()).toContain('Scope: entire account')
    await button('Remove all IQ quarantines only').trigger('click')
    expect(iqTestsAPI.overrideAccount).toHaveBeenCalledWith(15, 'release')
    expect(iqTestsAPI.listQuarantines).toHaveBeenCalledTimes(2)
  })

  it('displays a zero score and releases only the source group', async () => {
    const { button, wrapper } = await render({ scope: 'group', group_id: 7, score: 0, affected_group_ids: [7] })
    expect(wrapper.text()).toContain('Overall score 0')
    expect(wrapper.text()).toContain('Scope: this group only')
    expect(wrapper.text()).toContain('Unavailable in the source group')
    await button('Release this group').trigger('click')
    expect(iqTestsAPI.overrideAccount).toHaveBeenCalledWith(15, 'release', 7)
  })

  it('does not widen the release scope for a stopped account or missing group', async () => {
    const stopped = await render({ scope: 'group', group_id: 9, schedulable: false })
    await stopped.button('Remove only this group').trigger('click')
    expect(iqTestsAPI.overrideAccount).toHaveBeenCalledWith(15, 'release', 9)
    const missing = await render({ scope: 'group' })
    expect(missing.button('Release this group').attributes('disabled')).toBeDefined()
  })

  it('releases all groups for an account-wide record even with a source group', async () => {
    const { button } = await render({ scope: 'account', group_id: 7 })
    await button('Release all groups').trigger('click')
    expect(iqTestsAPI.overrideAccount).toHaveBeenCalledWith(15, 'release')
  })

  it('opens the source and recovery history and pauses a single cause', async () => {
    const { button, wrapper } = await render()
    await button('Source run').trigger('click')
    await button('Retest history').trigger('click')
    expect(wrapper.emitted('detail')).toEqual([[211]])
    expect(wrapper.emitted('history')).toEqual([[8]])
    await button('Pause retests').trigger('click')
    expect(iqTestsAPI.changeRetesting).toHaveBeenCalledWith(8, 'pause')
  })

  it('makes observation read-only', async () => {
    const { wrapper } = await render({ status: 'observed', spare_count: 0 })
    expect(wrapper.text()).toContain('Fewest available backups at decision time: 0')
    expect(wrapper.find('fieldset').exists()).toBe(false)
  })

  it('can hold the account or return a previously released account to automatic decisions', async () => {
    const active = await render({ scope: 'group', group_id: 7 })
    await active.button('Release all groups and take manual control').trigger('click')
    expect(iqTestsAPI.overrideAccount).toHaveBeenCalledWith(15, 'hold')
    const held = await render({ scope: 'group', group_id: 7, status: 'released', manual_override: true })
    await held.button('Return to automatic').trigger('click')
    expect(iqTestsAPI.overrideAccount).toHaveBeenCalledWith(15, 'auto')
  })
})
