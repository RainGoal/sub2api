import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h, reactive } from 'vue'
import GroupBadgesField from '../GroupBadgesField.vue'
import GroupDisplayBadge from '../GroupDisplayBadge.vue'
import { validGroupBadges } from '../groupBadges'
import type { GroupBadge } from '@/types'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)

function mountField(badges: GroupBadge[] = []) {
  const state = reactive({ badges })
  const host = defineComponent({ setup: () => () => h(GroupBadgesField, {
    modelValue: state.badges,
    'onUpdate:modelValue': (value: GroupBadge[]) => { state.badges = value }
  }) })
  return { wrapper: mount(host), state }
}

describe('GroupBadgesField', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-02T08:00:00Z'))
  })
  afterEach(() => vi.useRealTimers())

  it('adds localized presets, expires new arrivals in seven days, and caps the list at three', async () => {
    const { wrapper, state } = mountField()
    await wrapper.get('[data-badge-preset="new"]').trigger('click')
    expect(state.badges[0]).toEqual({ text: '上新', text_en: 'New', tone: 'accent', is_new: true, expires_at: '2026-12-09T08:00:00.000Z' })
    await wrapper.get('[data-badge-preset="promo"]').trigger('click')
    await wrapper.get('[data-badge-preset="stable"]').trigger('click')
    expect(state.badges[1]).toMatchObject({ text: '特惠', text_en: 'Promo', tone: 'warn' })
    expect(state.badges[2]).toMatchObject({ text: '高稳', text_en: 'Stable', tone: 'ok' })
    expect(wrapper.get('[data-badge-add]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-badge-preset="featured"]').attributes('disabled')).toBeDefined()
  })

  it('edits the draft without mutating input badges and counts Unicode code points', async () => {
    const original: GroupBadge[] = [{ text: '推荐', text_en: 'Featured', tone: 'accent' }]
    const { wrapper, state } = mountField(original)
    await wrapper.get('[data-badge-text]').setValue('😀'.repeat(13))
    await wrapper.get('[data-badge-text-en]').setValue('a'.repeat(21))
    expect(state.badges[0].text).toBe('😀'.repeat(12))
    expect(state.badges[0].text_en).toBe('a'.repeat(20))
    expect(original[0].text).toBe('推荐')
    await wrapper.get('[data-badge-tone]').setValue('info')
    await wrapper.get('[data-badge-new]').setValue(true)
    expect(state.badges[0]).toMatchObject({ tone: 'info', is_new: true })
    expect(wrapper.getComponent(GroupDisplayBadge).props('badge')).toEqual(state.badges[0])
  })

  it('supports permanent, quick and custom expiry, preserving UTC in the payload', async () => {
    const { wrapper, state } = mountField([{ text: '推荐', tone: 'accent' }])
    await wrapper.get('[data-badge-expiry]').setValue('14')
    expect(state.badges[0].expires_at).toBe('2026-12-16T08:00:00.000Z')
    await wrapper.get('[data-badge-expiry]').setValue('30')
    expect(state.badges[0].expires_at).toBe('2027-01-01T08:00:00.000Z')
    await wrapper.get('[data-badge-expiry]').setValue('custom')
    await wrapper.get('[data-badge-date]').setValue('2026-12-20T18:30')
    expect(state.badges[0].expires_at).toBe(new Date('2026-12-20T18:30').toISOString())
    await wrapper.get('[data-badge-expiry]').setValue('forever')
    expect(state.badges[0].expires_at).toBeUndefined()
    expect(wrapper.find('[data-badge-date]').exists()).toBe(false)
  })

  it('keeps expired badges visible, reorders them and emits an empty array to clear', async () => {
    const { wrapper, state } = mountField([
      { text: '旧标签', tone: 'warn', expires_at: '2026-12-02T08:00:00Z' },
      { text: '推荐', tone: 'accent' }
    ])
    expect(wrapper.text()).toContain('admin.groups.badges.expired')
    expect(wrapper.find('.line-through').exists()).toBe(true)
    await wrapper.get('[data-badge-row="1"] [data-badge-up]').trigger('click')
    expect(state.badges.map(badge => badge.text)).toEqual(['推荐', '旧标签'])
    await wrapper.get('[data-badge-row="0"] [data-badge-down]').trigger('click')
    expect(state.badges.map(badge => badge.text)).toEqual(['旧标签', '推荐'])
    await wrapper.get('[data-badge-row="0"] [data-badge-remove]').trigger('click')
    await wrapper.get('[data-badge-row="0"] [data-badge-remove]').trigger('click')
    expect(state.badges).toEqual([])
  })

  it('blocks client-side drafts that would fail the server contract', () => {
    expect(validGroupBadges([])).toBe(true)
    expect(validGroupBadges([{ text: '  推荐  ', text_en: '', tone: 'neutral' }])).toBe(true)
    expect(validGroupBadges([{ text: ' ', tone: 'accent' }])).toBe(false)
    expect(validGroupBadges([{ text: '推荐', text_en: 'a'.repeat(21), tone: 'accent' }])).toBe(false)
    expect(validGroupBadges([{ text: '推荐', tone: 'neutral', expires_at: 'invalid' }])).toBe(false)
    expect(validGroupBadges(Array.from({ length: 4 }, () => ({ text: '推荐', tone: 'accent' })))).toBe(false)
  })
})
