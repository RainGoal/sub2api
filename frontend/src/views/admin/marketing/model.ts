import type { Campaign, CampaignInput, Creative, Layout, Region, Target, Template } from '@/api/admin/marketing'
import ticket from './ticket.json'

export const paths = [
  '/dashboard', '/keys', '/group-monitor', '/model-tests', '/claude-pool', '/usage',
  '/errors', '/model-plaza', '/image-lab', '/video-lab', '/wallet', '/subscriptions',
  '/affiliate', '/sales', '/orders', '/invoices', '/profile'
]
export const internalPaths = [...paths, '/', '/docs']
export const devices = ['desktop', 'mobile'] as const
export const languages = ['zh-CN', 'en-US'] as const
export type Device = typeof devices[number]
export type Language = typeof languages[number]

export function createInput(source?: Campaign): CampaignInput {
  if (!source) return structuredClone(ticket) as CampaignInput
  const { name, priority, starts_at, ends_at, audience, trigger, frequency, creative } = source
  return JSON.parse(JSON.stringify({ name, priority, starts_at, ends_at, audience, trigger, frequency, creative }))
}

export function preset(template: Template): Creative {
  const c = createInput().creative
  if (template === 'ticket') return c
  c.template = template
  c.title = { 'zh-CN': '', 'en-US': '' }
  c.body = { 'zh-CN': '', 'en-US': '' }
  for (const device of devices) {
    const layout = c[device]
    layout.elements = []
    if (template === 'notice') layout.height = 260
    if (template === 'image_text') layout.height = 440
    if (template === 'poster') layout.height = layout.width * 1.25
    if (template === 'cutout') layout.radius = 0
  }
  return c
}

export function localTime(iso: string | null) {
  return iso ? new Date(Date.parse(iso) + 8 * 3600000).toISOString().slice(0, 16) : ''
}
export function timestamp(value: string) {
  return value ? new Date(value + '+08:00').toISOString() : null
}

export function safeTarget(target: Target): boolean {
  if (target.type === 'community') return true
  if (target.type === 'internal') return internalPaths.includes(target.url)
  const url = target.url
  if (target.type !== 'external' || !/^https:\/\/[^/@?#%]+(?:\/|$)/i.test(url) || /\s/.test(url)) return false
  try {
    const parsed = new URL(url)
    return !parsed.username && !parsed.password && !/[\\?#<>\p{Cc}]/u.test(decodeURIComponent(url))
  } catch { return false }
}

export function fit(region: Region, layout: Layout) {
  const clamp = (n: number, max: number) => Math.max(0, Math.min(n, max))
  region.w = clamp(region.w || 0.01, 1)
  region.h = clamp(region.h || 0.01, 1)
  if (region.type === 'qr') {
    const side = Math.min(region.w * layout.width, layout.height)
    region.w = side / layout.width
    region.h = side / layout.height
  }
  region.x = clamp(region.x, 1 - region.w)
  region.y = clamp(region.y, 1 - region.h)
}

export function addRegion(type: Region['type'], layout: Layout) {
  let index = layout.elements.length + 1
  while (layout.elements.some(e => e.id === type + index)) index++
  const region: Region = {
    id: type + index, type, x: 0.2, y: 0.4, w: type === 'qr' ? 0.3 : 0.6, h: 0.14,
    action: { type: 'community' }
  }
  if (type !== 'qr') region.label = { 'zh-CN': '查看详情', 'en-US': 'View details' }
  fit(region, layout)
  layout.elements.push(region)
  return region.id
}

export function imageOnly(template: Template) {
  return ['poster', 'custom', 'cutout'].includes(template)
}

export function validate(input: CampaignInput, publish = false) {
  const { audience: a, trigger, frequency, creative: c, starts_at, ends_at } = input
  if (!input.name.trim() || !Number.isInteger(input.priority)) return 'namePriority'
  if (publish && !starts_at) return 'missing_start'
  if (starts_at && ends_at && Date.parse(starts_at) >= Date.parse(ends_at)) return 'badRange'
  if (a.type === 'registered_range' && (!a.registered_from || !a.registered_to ||
    Date.parse(a.registered_from) >= Date.parse(a.registered_to))) return 'badRange'
  if (trigger.type === 'page' && (!trigger.paths.length || trigger.paths.some(p => !paths.includes(p)))) return 'paths'
  const positive = (v: unknown) => Number.isInteger(v) && Number(v) > 0
  if (!Number.isInteger(trigger.delay_ms) || trigger.delay_ms < 0 ||
    (frequency.type === 'interval' && !positive(frequency.interval_days)) ||
    (frequency.max_impressions !== null && !positive(frequency.max_impressions))) return 'badFrequency'
  if (publish && !imageOnly(c.template) && languages.some(lang => !c.title[lang]?.trim() || !c.body[lang]?.trim())) return 'bilingual'
  for (const device of devices) {
    const l = c[device]
    if (!positive(l.width) || !positive(l.height) || !Number.isInteger(l.radius) || l.radius < 0) return 'dimensions'
    if (publish && !['notice', 'ticket'].includes(c.template) && !l.asset_id) return 'needAssets'
    if (l.image_action && !safeTarget(l.image_action)) return 'unsafe'
    for (const e of l.elements) {
      if (!safeTarget(e.action)) return 'unsafe'
      if (e.type !== 'qr' && languages.some(lang => !e.label?.[lang]?.trim())) return 'bilingual'
      if (!(e.w > 0 && e.h > 0 && e.x >= 0 && e.y >= 0 && e.x + e.w <= 1 && e.y + e.h <= 1)) return 'dimensions'
    }
  }
  return ''
}
