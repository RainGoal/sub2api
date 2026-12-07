import { onScopeDispose, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import type { MonitorProbeAccount, MonitorProbeDiagnostic } from '@/api/admin/channelMonitorDiagnostics'

const messagePrefix = 'admin.channelMonitor.diagnostics.'

export function useMonitorDiagnosticLabels() {
  const { t, te } = useI18n()
  const text = (key: string, values: Record<string, string | number> = {}) => t(messagePrefix + key, values)

  function causeLabel(code: string, fallback = code) {
    const key = 'causeCodes.' + code
    return te(messagePrefix + key) ? text(key) : fallback
  }

  function reasonLabel(reason: string) {
    const key = 'reasons.' + reason
    return te(messagePrefix + key) ? text(key) : reason
  }

  function diagnosticLabel(diagnostic?: MonitorProbeDiagnostic | null) {
    if (!diagnostic) return text('missing')
    return causeLabel(diagnostic.cause_code ?? '', diagnostic.cause_summary || text('missing'))
  }

  function accountLabel(account: MonitorProbeAccount) {
    return account.account_name || text('accountId', { id: account.account_id })
  }

  return { text, causeLabel, reasonLabel, diagnosticLabel, accountLabel }
}

export function accountSearchLink(account: MonitorProbeAccount) {
  return { name: 'AdminAccounts', query: { search: account.account_name || undefined } }
}

export function useMonitorDiagnosticRequest<T>() {
  const data = shallowRef<T | null>(null)
  const loading = ref(false)
  const error = ref<'failed' | 'forbidden' | null>(null)
  let activeRequest: AbortController | null = null

  function clear() {
    activeRequest?.abort()
    activeRequest = null
    loading.value = false
    error.value = null
    data.value = null
  }

  async function load(fetchData: (signal: AbortSignal) => Promise<T>) {
    activeRequest?.abort()
    const request = new AbortController()
    activeRequest = request
    error.value = null
    loading.value = true

    try {
      const result = await fetchData(request.signal)
      if (!request.signal.aborted) data.value = result
    } catch (err) {
      if (request.signal.aborted) return
      const status = (err as { status?: number } | null)?.status
      error.value = status === 401 || status === 403 ? 'forbidden' : 'failed'
      if (error.value === 'forbidden') data.value = null
    } finally {
      if (activeRequest === request) {
        activeRequest = null
        loading.value = false
      }
    }
  }

  onScopeDispose(clear)
  return { data, loading, error, clear, load }
}
