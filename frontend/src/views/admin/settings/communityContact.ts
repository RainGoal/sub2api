import type { CommunityContact, CommunityContactItem, CommunityContactScene, CommunityLocalizedText } from '@/types'

export const communityContactLocales = ['zh-CN', 'en-US'] as const
export const communityContactScenes = ['general', 'sidebar', 'corporate', 'partner'] as const satisfies readonly CommunityContactScene[]
export const communityContactItemLimit = 12
export const communityContactTextLimits = [
  ['title', 120], ['tag', 32], ['badge', 24], ['description', 1000], ['number_label', 32],
] as const

export type CommunityContactForm = CommunityContact & Required<Pick<CommunityContact, 'notice' | 'items'>>
type CommunityLocale = keyof CommunityLocalizedText
type ItemTextField = typeof communityContactTextLimits[number][0]
type ItemField =
  | `${ItemTextField}.${CommunityLocale}`
  | 'id'
  | 'group_number'
  | 'invite_url'
  | 'qr_image_url'
  | 'default_for'

export type CommunityContactField = `notice.${CommunityLocale}` | 'items' | `items.${number}.${ItemField}`

export interface CommunityContactValidationError {
  field: CommunityContactField
  itemIndex?: number
  message: 'tooLong' | 'tooManyItems' | 'idInvalid' | 'idDuplicate' | 'groupNumberInvalid'
    | 'inviteUrlInvalid' | 'qrImageUrlInvalid' | 'sceneInvalid'
  limit?: number
}

const lineOrControl = /[\p{Cc}\u2028\u2029]/u
const itemID = /^[a-zA-Z0-9_-]{1,64}$/

function asRecord(value: unknown): Record<string, unknown> {
  return value !== null && typeof value === 'object' ? value as Record<string, unknown> : {}
}

function trim(value: string): string {
  return value.replace(/^\p{White_Space}+|\p{White_Space}+$/gu, '')
}

function asText(value: unknown): string {
  return typeof value === 'string' ? trim(value) : ''
}

function localizedText(value?: unknown): CommunityLocalizedText {
  const localized = asRecord(value)
  return { 'zh-CN': asText(localized['zh-CN']), 'en-US': asText(localized['en-US']) }
}

function contactChannels(value: Record<string, unknown>) {
  return {
    group_number: asText(value.group_number),
    invite_url: asText(value.invite_url),
    qr_image_url: asText(value.qr_image_url),
  }
}

export function nextCommunityContactItemID(used: ReadonlySet<string>): string {
  let number = 1
  while (used.has(`item-${number}`)) number++
  return `item-${number}`
}

export function normalizeCommunityContactItem(value?: unknown): CommunityContactItem {
  const item = asRecord(value)
  return {
    id: asText(item.id),
    title: localizedText(item.title),
    tag: localizedText(item.tag),
    badge: localizedText(item.badge),
    description: localizedText(item.description),
    number_label: localizedText(item.number_label),
    ...contactChannels(item),
    default_for: Array.isArray(item.default_for) ? [...new Set(item.default_for)] : [],
    enabled: item.enabled !== false,
    sort_order: typeof item.sort_order === 'number' && Number.isInteger(item.sort_order) ? item.sort_order : 0,
  }
}

export function normalizeCommunityContact(value?: unknown): CommunityContactForm {
  const contact = asRecord(value)
  const notice = localizedText(contact.notice)
  const items = Array.isArray(contact.items) ? contact.items.map(normalizeCommunityContactItem) : []
  const legacy = {
    group_name: localizedText(contact.group_name),
    description: localizedText(contact.description),
    ...contactChannels(contact),
  }
  if (items.length === 0 && (
    Object.values(legacy.group_name).some(Boolean) || Object.values(legacy.description).some(Boolean)
    || legacy.group_number || legacy.invite_url || legacy.qr_image_url
  )) {
    items.push(normalizeCommunityContactItem({ ...legacy, id: 'default', title: legacy.group_name }))
  }
  const used = new Set(items.map((item) => item.id))
  for (const item of items) {
    if (item.id) continue
    item.id = nextCommunityContactItemID(used)
    used.add(item.id)
  }
  items.sort((a, b) => a.sort_order - b.sort_order)
  items.forEach((item, index) => { item.sort_order = index })

  const primary = items.find((item) => item.enabled && (item.group_number || item.invite_url || item.qr_image_url))
  return {
    notice,
    items,
    group_name: primary ? { ...primary.title } : localizedText(),
    description: primary ? { ...primary.description } : localizedText(),
    ...contactChannels({ ...primary }),
  }
}

function isCommunityUrlAllowed(value: string, allowRootPath: boolean): boolean {
  for (const character of value) {
    const code = character.charCodeAt(0)
    if (character === '\\' || code <= 0x1f || (code >= 0x7f && code <= 0x9f)) return false
  }
  // Match net/url.Parse: path and fragment escapes must be valid; the query stays raw.
  const [beforeFragment = '', ...fragmentParts] = value.split('#')
  const pathAndAuthority = beforeFragment.split('?', 1)[0] ?? ''
  if ([pathAndAuthority, fragmentParts.join('#')].some((part) => /%(?![\da-f]{2})/i.test(part))) return false
  if (allowRootPath && value.startsWith('/')) return !value.startsWith('//')
  const authority = value.match(/^https?:\/\/([^/?#]*)/i)?.[1]
  if (!authority || authority.includes('@')) return false
  try {
    const parsed = new URL(value)
    return (parsed.protocol === 'http:' || parsed.protocol === 'https:')
      && !!parsed.hostname && !parsed.username && !parsed.password
  } catch {
    return false
  }
}

function exceeds(value: string, limit: number): boolean {
  return Array.from(trim(value)).length > limit
}

export function validateCommunityContact(value: CommunityContactForm): CommunityContactValidationError | null {
  for (const locale of communityContactLocales) {
    if (exceeds(value.notice[locale], 500)) return { field: `notice.${locale}`, message: 'tooLong', limit: 500 }
  }
  if (value.items.length > communityContactItemLimit) {
    return { field: 'items', message: 'tooManyItems', limit: communityContactItemLimit }
  }
  const ids = new Set<string>()
  for (const [itemIndex, item] of value.items.entries()) {
    const error = (field: ItemField, message: CommunityContactValidationError['message'], limit?: number): CommunityContactValidationError => ({
      field: `items.${itemIndex}.${field}`, itemIndex, message, ...(limit === undefined ? {} : { limit }),
    })
    const id = trim(item.id)
    if (id) {
      if (!itemID.test(id)) return error('id', 'idInvalid')
      if (ids.has(id)) return error('id', 'idDuplicate')
      ids.add(id)
    }
    for (const [field, limit] of communityContactTextLimits) {
      for (const locale of communityContactLocales) {
        if (exceeds(item[field][locale], limit)) return error(`${field}.${locale}`, 'tooLong', limit)
      }
    }
    if (lineOrControl.test(item.group_number)) return error('group_number', 'groupNumberInvalid')
    if (exceeds(item.group_number, 64)) return error('group_number', 'tooLong', 64)
    for (const field of ['invite_url', 'qr_image_url'] as const) {
      const url = trim(item[field])
      if (exceeds(url, 2048)) return error(field, 'tooLong', 2048)
      if (url && !isCommunityUrlAllowed(url, field === 'qr_image_url')) {
        return error(field, field === 'invite_url' ? 'inviteUrlInvalid' : 'qrImageUrlInvalid')
      }
    }
    if (item.default_for?.some((scene) => !communityContactScenes.includes(scene))) {
      return error('default_for', 'sceneInvalid')
    }
  }
  return null
}
