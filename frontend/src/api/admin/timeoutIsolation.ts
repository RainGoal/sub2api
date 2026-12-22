import { apiClient } from '@/api/client'

const path = '/admin/timeout-isolation'

export type TimeoutOverride = 'allow' | 'deny'
export interface TimeoutPolicy {
  group_id: number
  revision: number
  enabled: boolean
  timeout_seconds: number
  high_timeout_seconds: number
  max_switches: number
  large_request_replay_mode?: 'legacy' | 'observe' | 'enabled'
  total_seconds: number
  isolate: boolean
  min_available?: number
  window_minutes: number
  threshold: number
  cooldown_minutes: number
  recovery_mode: 'auto' | 'manual'
  recovery_cron: string
  passes: number
  max_probes: number
  max_minutes: number
  notify: boolean
  overrides: Partial<Record<number, TimeoutOverride>>
}

export type TimeoutAction = 'pause' | 'resume' | 'release' | 'retest'
export type TimeoutStatus = 'active' | 'paused' | 'manual' | 'released'
export interface TimeoutEvent {
  group_id: number
  account_id: number
  revision: number
  attempt_id: number
  next_account_id: number
  request_id: string
  kind: 'timeout' | 'switch' | 'saved' | 'success' | 'probe_pass' | 'probe_fail' | 'blocked'
    | 'isolated' | 'released' | 'manual' | 'paused' | 'resumed'
  model: string
  effort: string
  phase: string
  reason: string
  elapsed_ms: number
  cost: number | null
  at: string
}

export interface TimeoutCase {
  id: number
  group_id: number
  account_id: number
  group_name: string
  account_name: string
  model: string
  effort: string
  status: TimeoutStatus
  reason: string
  failures: number
  passes: number
  required_passes: number
  probes: number
  started_at: string
  next_at: string | null
  released_at: string | null
  last_ms: number
  version: number
  schedulable: boolean
  blockers: string[] | null
  events: TimeoutEvent[] | null
}

export interface TimeoutFilter {
  group_id?: number
  account_id?: number
  status?: TimeoutStatus
  page: number
  page_size: number
}

export type ProtectionReason = 'min_available' | 'capacity_unknown'

export interface ProtectionEvent {
  id: number
  trigger_id: number
  group_id: number
  group_name: string
  account_id: number
  account_name: string
  at: string
  reason: ProtectionReason
  model: string
  limited_model?: string
  endpoint?: string
  min_available: number
  remaining: number | null
  revision: number
}

export interface ProtectionPage {
  items: ProtectionEvent[]
  total: number
  page: number
  page_size: number
}

export interface TimeoutStats {
  protected_count?: number
  capacity_unknown_count?: number
  timeouts: number
  switches: number
  saved: number
  isolated: number
  recovered: number
  relapses: number
  probe_cost: number
}

export interface TimeoutPage {
  items: TimeoutCase[]
  total: number
  page: number
  page_size: number
  stats: TimeoutStats
}

export const timeoutIsolationAPI = {
  async policy(groupId: number) {
    return (await apiClient.get<TimeoutPolicy & { base_available?: number | null }>(path + '/groups/' + groupId)).data
  },
  async save(policy: TimeoutPolicy): Promise<TimeoutPolicy> {
    return (await apiClient.put<TimeoutPolicy>(path + '/groups/' + policy.group_id, policy)).data
  },
  async protection(params: Omit<TimeoutFilter, 'status'> & { reason?: ProtectionReason }): Promise<ProtectionPage> {
    return (await apiClient.get<ProtectionPage>(path + '/protection-events', { params })).data
  },
  async list(params: TimeoutFilter): Promise<TimeoutPage> {
    return (await apiClient.get<TimeoutPage>(path + '/cases', { params })).data
  },
  async get(id: number): Promise<TimeoutCase> {
    return (await apiClient.get<TimeoutCase>(path + '/cases/' + id)).data
  },
  async action(id: number, action: TimeoutAction): Promise<{ success: boolean }> {
    const url = path + '/cases/' + id + '/' + action
    // A manual probe runs synchronously and may wait up to 3600s for first output.
    if (action === 'retest') return (await apiClient.post<{ success: boolean }>(url, undefined, { timeout: 3660000 })).data
    return (await apiClient.post<{ success: boolean }>(url)).data
  }
}
