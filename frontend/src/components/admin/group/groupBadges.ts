import type { GroupBadge, GroupBadgeTone } from '@/types'

export const groupBadgeToneClasses: Record<GroupBadgeTone, string> = {
  accent: 'bg-primary-50 text-primary-700 dark:bg-primary-900/30 dark:text-primary-300',
  ok: 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300',
  info: 'bg-blue-50 text-blue-700 dark:bg-blue-900/30 dark:text-blue-300',
  warn: 'bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300',
  neutral: 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
}

export function isGroupBadgeExpired(badge: GroupBadge, now = Date.now()): boolean {
  return Boolean(badge.expires_at && new Date(badge.expires_at).getTime() <= now)
}

export function validGroupBadges(badges: GroupBadge[]): boolean {
  return badges.length <= 3 && badges.every(badge => {
    const length = Array.from(badge.text.trim()).length
    return length >= 1 && length <= 12 && Array.from((badge.text_en ?? '').trim()).length <= 20
      && Object.prototype.hasOwnProperty.call(groupBadgeToneClasses, badge.tone)
      && (!badge.expires_at || Number.isFinite(new Date(badge.expires_at).getTime()))
  })
}
