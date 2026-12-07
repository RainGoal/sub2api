/// <reference lib="es2022.intl" />

export const groupBadgeIcons = [
  '✨', '⚡', '🔥', '🚀', '💎', '👑', '🎯', '🌟', '⭐', '💫', '🏆',
  '🎁', '💥', '🔮', '🚄', '🛸', '🧠', '📌', '🆕', '♾️', '🛡️', '🏷️'
]

const graphemeSegmenter = typeof Intl.Segmenter === 'function'
  ? new Intl.Segmenter(undefined, { granularity: 'grapheme' })
  : null

// Keep emoji sequences usable on browsers without Intl.Segmenter.
const fallbackGraphemes = /\p{Regional_Indicator}{1,2}|[^\u200D](?:[\p{Mark}\p{Emoji_Modifier}\u{E0020}-\u{E007F}])*(?:\u200D[^\u200D](?:[\p{Mark}\p{Emoji_Modifier}\u{E0020}-\u{E007F}])*)*/gu
const emojiPresentation = /[\p{Emoji_Presentation}\uFE0F\u20E3]/u

function graphemes(text: string): Iterable<string> {
  if (!graphemeSegmenter) return text.match(fallbackGraphemes) ?? []
  return Array.from(graphemeSegmenter.segment(text), part => part.segment)
}

export function limitBadgeText(text: string, limit: number): string {
  if (Array.from(text).length <= limit) return text
  let result = ''
  let remaining = limit
  for (const character of graphemes(text)) {
    remaining -= Array.from(character).length
    if (remaining < 0) break
    result += character
  }
  return result
}

export function sameBadgeIcon(first: string, second: string): boolean {
  return first.replace(/\uFE0F/g, '') === second.replace(/\uFE0F/g, '')
}

export function badgeIconPrefix(text: string): string {
  const first = Array.from(graphemes(text.trimStart()))[0] ?? ''
  return emojiPresentation.test(first) || groupBadgeIcons.some(icon => sameBadgeIcon(icon, first))
    ? first
    : ''
}

export function setBadgeIcon(text: string, icon: string, limit: number): string {
  const trimmed = text.trim()
  const current = badgeIconPrefix(trimmed)
  const body = trimmed.slice(current.length).trimStart()
  if (!icon || sameBadgeIcon(current, icon)) return body
  return limitBadgeText(body ? `${icon} ${body}` : icon, limit).trimEnd()
}
