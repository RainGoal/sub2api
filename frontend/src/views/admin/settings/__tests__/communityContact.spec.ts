import { describe, expect, it } from 'vitest'
import { normalizeCommunityContact, normalizeCommunityContactItem, validateCommunityContact } from '../communityContact'

const blank = { 'zh-CN': '', 'en-US': '' }
const editableContact = () => normalizeCommunityContact({ items: [{}] })

describe('community contact settings validation', () => {
  it('fills missing fields and migrates legacy data into an editable item', () => {
    const empty = {
      notice: blank, items: [], group_name: blank, description: blank,
      group_number: '', invite_url: '', qr_image_url: '',
    }
    expect(normalizeCommunityContact()).toEqual(empty)
    expect(normalizeCommunityContact(null)).toEqual(empty)
    const title = { 'zh-CN': '测试群', 'en-US': '' }
    const contact = normalizeCommunityContact({ group_name: { 'zh-CN': '  测试群  ' }, group_number: ' @test ' })
    expect(contact).toEqual({
      ...empty, group_name: title, group_number: '@test',
      items: [expect.objectContaining({ id: 'default', title, group_number: '@test', enabled: true, sort_order: 0 })],
    })
    expect(normalizeCommunityContact({ description: { 'en-US': 'Details only' } }).items[0].description['en-US']).toBe('Details only')
    expect(validateCommunityContact(normalizeCommunityContact())).toBeNull()
  })

  it('sorts stably, assigns unique IDs, and derives the legacy fields from the first usable item', () => {
    const contact = normalizeCommunityContact({
      notice: { 'en-US': ' **Events** ' },
      group_number: 'stale',
      items: [
        { id: ' item-1 ', group_number: '@later', sort_order: 99 },
        { enabled: false, group_number: '@off', sort_order: -1 },
        { title: { 'en-US': 'No contact' }, sort_order: 0 },
        {
          id: 'chat', title: { 'en-US': ' Chat ' }, tag: { 'en-US': ' News ' }, badge: { 'en-US': ' New ' },
          description: { 'zh-CN': ' 说明 ' }, number_label: { 'en-US': ' Email ' },
          group_number: ' team@example.com ', default_for: ['sidebar', 'general', 'sidebar'], sort_order: 0,
        },
      ],
    })
    expect(contact.notice['en-US']).toBe('**Events**')
    expect(contact.items.map(({ id, sort_order, enabled }) => [id, sort_order, enabled])).toEqual([
      ['item-2', 0, false], ['item-3', 1, true], ['chat', 2, true], ['item-1', 3, true],
    ])
    expect(contact.items[2]).toMatchObject({
      tag: { 'en-US': 'News' }, badge: { 'en-US': 'New' }, number_label: { 'en-US': 'Email' },
      default_for: ['sidebar', 'general'],
    })
    expect(contact).toMatchObject({
      group_name: { 'en-US': 'Chat' }, description: { 'zh-CN': '说明' }, group_number: 'team@example.com',
    })
    expect(normalizeCommunityContact({
      ...contact, items: [{ group_number: '@off', enabled: false }, { title: { 'en-US': 'Empty' } }],
    })).toMatchObject({ group_name: blank, group_number: '', invite_url: '', qr_image_url: '' })
  })

  it('allows either language to remain empty and counts Unicode characters after trimming', () => {
    const contact = editableContact()
    const item = contact.items[0]
    contact.notice['en-US'] = ` ${'😀'.repeat(500)} `
    item.title['zh-CN'] = '😀'.repeat(120)
    item.description['zh-CN'] = '字'.repeat(1000)
    expect(validateCommunityContact(contact)).toBeNull()
    contact.notice['en-US'] += '字'
    expect(validateCommunityContact(contact)?.field).toBe('notice.en-US')
  })

  it.each([
    ['title', 120], ['tag', 32], ['badge', 24], ['description', 1000], ['number_label', 32],
  ] as const)('pinpoints oversized %s in the second item', (field, limit) => {
    const contact = normalizeCommunityContact({ items: [{}, {}] })
    contact.items[1][field]['en-US'] = '😀'.repeat(limit + 1)
    expect(validateCommunityContact(contact)).toEqual({
      field: `items.1.${field}.en-US`, itemIndex: 1, message: 'tooLong', limit,
    })
  })

  it('rejects too many items, duplicate or invalid IDs, and unknown scenes', () => {
    const contact = editableContact()
    contact.items.push(...Array.from({ length: 12 }, () => normalizeCommunityContactItem()))
    expect(validateCommunityContact(contact)?.field).toBe('items')
    contact.items = [contact.items[0], normalizeCommunityContactItem({ id: ' item-1 ' })]
    expect(validateCommunityContact(contact)?.message).toBe('idDuplicate')
    contact.items[1].id = '?'
    expect(validateCommunityContact(contact)?.message).toBe('idInvalid')
    contact.items[1] = normalizeCommunityContactItem({ default_for: ['side'] })
    expect(validateCommunityContact(contact)?.field).toBe('items.1.default_for')
  })

  it.each(['123 456', '１２３', '微信号', 'test@example.com', '@telegram', '群'.repeat(64)])('allows contact text: %s', (value) => {
    const contact = editableContact()
    contact.items[0].group_number = ` ${value} `
    expect(validateCommunityContact(contact)).toBeNull()
  })

  it.each(['example\n', '\texample', 'line\u2028break', 'test\u0000', '群'.repeat(65)])('rejects invalid contact text: %s', (value) => {
    const contact = editableContact()
    contact.items[0].group_number = value
    expect(validateCommunityContact(contact)?.field).toBe('items.0.group_number')
  })

  it.each([
    'javascript:alert(1)', 'data:image/png;base64,AA', '//example.com/join',
    '/join', 'https:///example.com', 'https://user:pass@example.com/join',
    'https://@example.com/join', 'https://example.com/\\join', 'https://example.com/jo\nin',
    'https://example.com/join%zz', 'https://example.com/%2', 'https://example.com/join?code=x#%q0',
  ])('rejects unsafe invitation URLs: %s', (value) => {
    const contact = editableContact()
    contact.items[0].invite_url = value
    expect(validateCommunityContact(contact)?.field).toBe('items.0.invite_url')
  })

  it.each([
    '//example.com/qr.png', '/\\example.com/qr.png', '/qr\u0000.png', 'data:image/png;base64,AA',
    '/qr%zz.png', '/qr.png#%', 'https://example.com/qr.png#%zz',
  ])('rejects unsafe QR image URLs: %s', (value) => {
    const contact = editableContact()
    contact.items[0].qr_image_url = value
    expect(validateCommunityContact(contact)?.field).toBe('items.0.qr_image_url')
  })

  it('accepts valid path and fragment escapes while preserving raw query values', () => {
    const contact = normalizeCommunityContact({
      invite_url: 'https://example.com/join%20us?code=%zz#step%201',
      qr_image_url: '/qr%20code.png?name=%zz#image%202',
    })
    expect(validateCommunityContact(contact)).toBeNull()
  })

  it('accepts root QR paths and preserves trimmed HTTP(S) links', () => {
    const contact = normalizeCommunityContact({
      group_number: `  ${'1'.repeat(32)}  `,
      invite_url: '  HTTPS://Example.com/join?code=AbC  ',
      qr_image_url: '/images/community-qr.png',
    })
    expect(validateCommunityContact(contact)).toBeNull()
    expect(contact.invite_url).toBe('HTTPS://Example.com/join?code=AbC')
    const item = contact.items[0]
    item.qr_image_url = 'http://example.com/qr.png'
    expect(validateCommunityContact(contact)).toBeNull()
    item.invite_url = `https://example.com/${'字'.repeat(2028)}`
    expect(validateCommunityContact(contact)).toBeNull()
    item.invite_url += '字字'
    expect(validateCommunityContact(contact)).toEqual({
      field: 'items.0.invite_url', itemIndex: 0, message: 'tooLong', limit: 2048,
    })
  })
})
