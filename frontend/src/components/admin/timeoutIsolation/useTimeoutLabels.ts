import { useI18n } from 'vue-i18n'
import { extractApiErrorMessage } from '@/utils/apiError'

export function useTimeoutLabels() {
  const { t, te, n } = useI18n()
  function label(key: string, args: Record<string, string | number> = {}) {
    return t('admin.timeoutIsolation.' + key, args)
  }
  function reason(value: string) {
    const key = 'reasons.' + value
    if (te('admin.timeoutIsolation.' + key)) return label(key)
    if (te('admin.timeoutIsolation.events.' + value)) return label('events.' + value)
    return value
  }
  function probeInfo(value: string) {
    // The API appends token counts to the reason when usage is available.
    const match = /(?:^| )input_tokens=(\d+) output_tokens=(\d+) cached_tokens=(\d+)$/.exec(value)
    return {
      reason: match ? value.slice(0, match.index) : value,
      usage: match ? label('usage', { input: match[1], output: match[2], cached: match[3] }) : label('unknownUsage')
    }
  }
  function message(error: unknown, fallback = 'loadError') {
    const status = (error as { status?: number } | null)?.status
    if (status === 403) return label('forbidden')
    if (status === 409) return label('conflict')
    return extractApiErrorMessage(error, label(fallback))
  }
  function cost(amount: number | null) {
    return amount == null ? label('unknown') : n(amount, { style: 'currency', currency: 'USD', maximumFractionDigits: 8 })
  }
  return { label, reason, message, cost, probeInfo }
}
