import { DOMWrapper, enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h, nextTick, reactive } from 'vue'
import GroupBadgesField from '../GroupBadgesField.vue'
import GroupDisplayBadge from '../GroupDisplayBadge.vue'
import { validGroupBadges } from '../groupBadges'
import type { GroupBadge } from '@/types'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)

function mountField(badges: GroupBadge[] = []) {
  const state = reactive({ badges, disabled: false })
  const host = defineComponent({ setup: () => () => h(GroupBadgesField, {
    modelValue: state.badges,
    disabled: state.disabled,
    'onUpdate:modelValue': (value: GroupBadge[]) => { state.badges = value }
  }) })
  return { wrapper: mount(host, { attachTo: document.body }), state }
}

const badgeIconPopover = '[data-badge-icon-popover]'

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

  it('selects and clears an icon for one badge independently of other rows', async () => {
    const original: GroupBadge[] = [
      { text: 'Stable', tone: 'ok' },
      { text: 'Featured', text_en: 'Featured in English', tone: 'accent' },
    ]
    const { wrapper, state } = mountField(original)
    const body = new DOMWrapper(document.body)
    const firstTrigger = wrapper.get('[data-badge-icon-trigger="0"]')
    const secondTrigger = wrapper.get('[data-badge-icon-trigger="1"]')

    await secondTrigger.trigger('click')
    expect(wrapper.find(badgeIconPopover).exists()).toBe(false)
    expect(body.findAll(badgeIconPopover)).toHaveLength(1)
    expect(secondTrigger.attributes('aria-expanded')).toBe('true')
    const rocket = body.get('[data-badge-icon="🚀"]')
    await rocket.trigger('pointerdown')
    expect(body.find(badgeIconPopover).exists()).toBe(true)
    await rocket.trigger('click')
    expect(body.find(badgeIconPopover).exists()).toBe(false)
    expect(secondTrigger.attributes('aria-expanded')).toBe('false')
    expect(document.activeElement).toBe(secondTrigger.element)
    expect(state.badges[1]).toEqual({ ...original[1], text: '🚀 Featured' })
    expect(state.badges[0]).toEqual(original[0])
    expect(original[1].text).toBe('Featured')
    expect(wrapper.findAllComponents(GroupDisplayBadge)[1].text()).toContain('🚀 Featured')

    await firstTrigger.trigger('click')
    await body.get('[data-badge-icon="🛡️"]').trigger('click')
    await secondTrigger.trigger('click')
    expect(body.get('[data-badge-icon="🚀"]').attributes('aria-pressed')).toBe('true')
    await body.get('[data-badge-icon-clear]').trigger('click')
    expect(state.badges.map(badge => badge.text)).toEqual(['🛡️ Stable', 'Featured'])
    expect(state.badges[1]).toEqual(original[1])
    expect(body.find(badgeIconPopover).exists()).toBe(false)
  })

  it('replaces a selected prefix while preserving the rest of the badge', async () => {
    const original: GroupBadge = {
      text: '🛡️ 稳定',
      text_en: 'Stable',
      tone: 'ok',
      is_new: true,
      expires_at: '2026-12-09T08:00:00.000Z',
    }
    const { wrapper, state } = mountField([original])
    const body = new DOMWrapper(document.body)
    await wrapper.get('[data-badge-icon-trigger="0"]').trigger('click')

    const selected = body.get('[data-badge-icon="🛡️"]')
    expect(selected.attributes('aria-pressed')).toBe('true')
    expect(document.activeElement).toBe(selected.element)
    await body.get('[data-badge-icon="🔥"]').trigger('click')

    expect(state.badges[0]).toEqual({ ...original, text: '🔥 稳定' })
    expect(wrapper.getComponent(GroupDisplayBadge).text()).toContain('🔥 稳定')
  })

  it.each([
    { label: '', expected: '🚀' },
    { label: '12345678🛡️😀', expected: '🚀 12345678🛡️' },
    { label: '123456789🛡️', expected: '🚀 123456789' },
  ])('keeps the icon and whole graphemes within the text limit for "$label"', async ({ label, expected }) => {
    const { wrapper, state } = mountField([{ text: label, tone: 'accent' }])
    const body = new DOMWrapper(document.body)
    await wrapper.get('[data-badge-icon-trigger="0"]').trigger('click')
    await body.get('[data-badge-icon="🚀"]').trigger('click')

    expect(state.badges[0].text).toBe(expected)
    expect(validGroupBadges(state.badges)).toBe(true)
  })

  it('keeps one picker open and closes it on Escape or an outside press', async () => {
    const { wrapper, state } = mountField([
      { text: 'Stable', tone: 'ok' },
      { text: 'Featured', tone: 'accent' },
    ])
    const body = new DOMWrapper(document.body)
    const firstTrigger = wrapper.get('[data-badge-icon-trigger="0"]')
    const secondTrigger = wrapper.get('[data-badge-icon-trigger="1"]')

    await firstTrigger.trigger('click')
    await secondTrigger.trigger('click')
    expect(body.findAll(badgeIconPopover)).toHaveLength(1)
    const firstOption = body.get('[data-badge-icon="✨"]')
    expect(document.activeElement).toBe(firstOption.element)
    await firstOption.trigger('keydown', { key: 'Escape' })
    expect(body.find(badgeIconPopover).exists()).toBe(false)
    expect(document.activeElement).toBe(secondTrigger.element)

    await secondTrigger.trigger('click')
    document.body.dispatchEvent(new Event('pointerdown', { bubbles: true }))
    await nextTick()
    expect(body.find(badgeIconPopover).exists()).toBe(false)
    expect(state.badges.map(badge => badge.text)).toEqual(['Stable', 'Featured'])
  })

  it('closes an open picker when the field is disabled', async () => {
    const { wrapper, state } = mountField([{ text: 'Stable', tone: 'ok' }])
    const body = new DOMWrapper(document.body)
    const trigger = wrapper.get('[data-badge-icon-trigger="0"]')
    await trigger.trigger('click')
    expect(body.find(badgeIconPopover).exists()).toBe(true)

    state.disabled = true
    await nextTick()
    expect(body.find(badgeIconPopover).exists()).toBe(false)
    await trigger.trigger('click')
    expect(body.find(badgeIconPopover).exists()).toBe(false)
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
