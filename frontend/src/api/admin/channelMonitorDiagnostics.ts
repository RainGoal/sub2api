import { apiClient } from '../client'
import type { CheckMode, HistoryItem, Provider } from './channelMonitor'

export type MonitorDiagnosticWindow = '1h' | '6h' | '24h' | '7d'
export type MonitorDiagnosticStatus = 'all' | 'abnormal' | 'degraded' | 'error'
export type MonitorProbeOutcome = 'success' | 'probe_timeout' | 'upstream_error' | 'local_error'

export interface MonitorProbeAccount {
  account_id: number
  account_name: string
  account_type?: string
  priority: number
  reason?: string
}

export interface MonitorProbePoolSnapshot {
  total_accounts: number
  schedulable_accounts: number
  model_supported_accounts: number
  eligible_accounts?: number
  timeout_checked?: boolean
  after_timeout?: number
  filtered_timeout?: MonitorProbeAccount[] | null
  timeout_exhausted?: boolean
  filtered_disabled?: MonitorProbeAccount[] | null
  filtered_model_unsupported?: MonitorProbeAccount[] | null
  filtered_cooldown?: MonitorProbeAccount[] | null
}

export interface MonitorProbeAttempt extends MonitorProbeAccount {
  seq: number
  duration_ms: number
  status_code?: number
  outcome: MonitorProbeOutcome
  error_type?: string
  error_message?: string
  failover_triggered?: boolean
}

export interface MonitorProbeDiagnostic {
  version: number
  probe_id: string
  cause_code?: string
  cause_summary?: string
  degraded_threshold_ms: number
  attempt_timeout_ms: number
  total_latency_ms: number
  final_http_status?: number
  group_id?: number
  pool_snapshot?: MonitorProbePoolSnapshot | null
  attempts?: MonitorProbeAttempt[] | null
  external_endpoint?: boolean
}

export interface MonitorDiagnosticParams {
  window?: MonitorDiagnosticWindow
  status?: MonitorDiagnosticStatus
  model?: string
  limit?: number
}

export interface MonitorAccountAttribution extends MonitorProbeAccount {
  degraded_impact_count: number
  degraded_impact_rate: number
  error_impact_count: number
  error_impact_rate: number
  probe_timeout_count: number
  upstream_error_count: number
  status_code_counts: Record<string, number> | null
  final_success_count: number
  final_success_avg_ms: number | null
  last_issue_at: string | null
}

export interface MonitorDiagnosticsResponse {
  monitor: {
    id: number
    name: string
    provider: Provider
    group_id: number | null
    group_name: string
    primary_model: string
    extra_models: string[]
    check_mode: CheckMode
  }
  coverage: Pick<MonitorProbePoolSnapshot, 'total_accounts' | 'schedulable_accounts' | 'model_supported_accounts'> & {
    bound_group_id: number | null
    group_name: string
    single_point_risk: boolean
    covered_accounts: MonitorProbeAccount[]
    excluded_accounts: MonitorProbeAccount[]
  }
  summary: {
    total_checks: number
    operational_count: number
    degraded_count: number
    error_count: number
    cause_code_counts: Record<string, number>
  }
  account_attribution: MonitorAccountAttribution[]
  items: (HistoryItem & { diagnostic?: MonitorProbeDiagnostic | null })[]
}

export interface MonitorUnstableAccountsResponse {
  items: (MonitorAccountAttribution & { affected_monitors: { id: number; name: string }[] })[]
}

export interface MonitorUnstableAccountsParams {
  window?: Exclude<MonitorDiagnosticWindow, '7d'>
  limit?: number
}

export async function getDiagnostics(
  id: number,
  params: MonitorDiagnosticParams = {},
  options?: { signal?: AbortSignal },
): Promise<MonitorDiagnosticsResponse> {
  const { data } = await apiClient.get<MonitorDiagnosticsResponse>(`/admin/channel-monitors/${id}/diagnostics`, {
    params,
    signal: options?.signal,
  })
  return data
}

export async function listUnstableAccounts(
  params: MonitorUnstableAccountsParams = {},
  options?: { signal?: AbortSignal },
): Promise<MonitorUnstableAccountsResponse> {
  const { data } = await apiClient.get<MonitorUnstableAccountsResponse>('/admin/channel-monitors/unstable-accounts', {
    params,
    signal: options?.signal,
  })
  return data
}
