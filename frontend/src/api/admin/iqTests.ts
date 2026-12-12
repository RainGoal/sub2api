import { apiClient, buildApiUrl } from '@/api/client'
import { ADMIN_UI_REQUEST_HEADER } from '@/api/adminUIRequest'
import { refreshAuthTokens } from '@/api/tokenRefresh'
import { getLocale } from '@/i18n'

const path = '/admin/iq-tests'
export const renderModes = ['svg', 'html', 'markdown', 'text', 'json'] as const
export const categories = ['svg', 'reasoning', 'coding', 'instruction', 'custom'] as const
export const verdicts = ['excellent', 'normal', 'degraded', 'abnormal'] as const
export const statuses = ['running', 'success', 'failed', 'timeout'] as const
export const reasoningEfforts = ['minimal', 'low', 'medium', 'high', 'xhigh', 'max', 'ultra'] as const

export type IQRenderMode = typeof renderModes[number]
export type IQVerdict = typeof verdicts[number]
export type IQStatus = typeof statuses[number]
export type IQTargetType = 'account' | 'group'
export type IQReasoningEffort = typeof reasoningEfforts[number]
export type IQJudgeStatus = 'skipped' | 'pending' | 'running' | 'completed' | 'failed'

export interface IQSettings {
  iq_test_notify_emails?: string[]
  iq_test_smtp_ready?: boolean
  iq_test_timezone?: string
  iq_test_enabled: boolean
  iq_test_public_enabled: boolean
  iq_test_public_require_auth: boolean
  iq_test_judge_enabled: boolean
  iq_test_judge_account_id: number
  iq_test_judge_model_id: string
  iq_test_judge_timeout_seconds: number
  iq_test_judge_reasoning_effort: IQReasoningEffort | ''
}

export interface IQValidationRules extends Record<string, unknown> {
  exact_text?: string
  must_contain_all?: string[]
  must_contain_any?: string[]
  must_not_contain?: string[]
  regex_match?: string
  min_output_chars?: number
  required_keys?: string[]
  expected_json_fields?: Record<string, unknown>
  require_viewbox?: boolean
  min_svg_primitives?: number
  require_animation?: boolean
  min_artifact_bytes?: number
}

export interface IQPromptInput {
  slug?: string | null
  name: string
  description: string
  category: typeof categories[number]
  render_mode: IQRenderMode
  system_prompt: string
  user_prompt: string
  max_tokens: number
  temperature?: number | null
  reasoning_effort?: string | null
  timeout_seconds: number
  validation_rules: IQValidationRules
  judge_enabled: boolean
  judge_rubric: string
  pass_score: number
  excellent_score: number
  allow_public: boolean
  public_show_prompt?: boolean
  public_show_response?: boolean
  public_show_artifact?: boolean
  public_show_explanation?: boolean
  enabled: boolean
  sort_order: number
}

export interface IQPrompt extends IQPromptInput {
  id: number
  is_builtin: boolean
}

export interface IQRun {
  id: number
  batch_id?: string | null
  schedule_id?: number | null
  trigger_source?: 'manual_account' | 'manual_group' | 'manual_batch' | 'scheduled' | 'iq_recovery'
  target_type: IQTargetType
  prompt_id?: number | null
  prompt_snapshot?: {
    name?: string
    render_mode?: IQRenderMode
    allow_public?: boolean
    reasoning_effort?: string | null
    max_tokens?: number
    timeout_seconds?: number
    pass_score?: number
  }
  group_id?: number | null
  account_id?: number | null
  account_name?: string
  requested_model: string
  resolved_model?: string
  status: IQStatus
  response_text?: string
  thinking_text?: string
  extracted_artifact?: string
  artifact_mime?: string
  format_valid?: boolean | null
  latency_ms?: number | null
  first_token_ms?: number | null
  output_chars?: number | null
  error_message?: string
  admin_verdict?: IQVerdict | '' | null
  admin_note?: string
  rule_score?: number | null
  rule_details?: { rule: string; passed: boolean; detail: string }[]
  auto_score?: number | null
  auto_verdict?: IQVerdict | '' | null
  judge_status?: IQJudgeStatus
  judge_score?: number | null
  judge_summary?: string | null
  judge_model?: string | null
  judge_dimensions?: Record<string, number>
  judge_error?: string
  baseline_score?: number | null
  baseline_delta?: number | null
  degradation_reason?: string
  is_public: boolean
  started_at: string
  finished_at?: string | null
}

export interface IQReview {
  admin_verdict: IQVerdict | ''
  admin_note: string
  is_public: boolean
}

export interface IQRunRequest {
  model_id: string
  prompt_id?: number
  custom_prompt?: string
  render_mode?: IQRenderMode
  reasoning_effort?: IQReasoningEffort | ''
  max_tokens?: number
  timeout_seconds?: number
}

export interface IQRunFilters {
  quarantine_id?: number
  group_id?: number
  schedule_id?: number
  batch_id?: string
  account_id?: number
  model?: string
  prompt_id?: number
  status?: IQStatus
  admin_verdict?: IQVerdict
  auto_verdict?: IQVerdict
  page?: number
  page_size?: number
}

export interface IQGroupOverviewItem {
  group_id: number
  requested_model: string
  prompt_id: number | null
  prompt_name: string
  latest_run_id: number
  latest_score: number | null
  effective_verdict: IQVerdict | '' | null
  average_score: number | null
  baseline_delta: number | null
  scores: { score: number | null; finished_at: string }[]
  consecutive_degraded: number
  alert: boolean
}

export function iqJudgeIsActive(status?: IQJudgeStatus): boolean {
  return status === 'pending' || status === 'running'
}

export interface IQQuarantinePolicy {
  mode: 'off' | 'observe' | 'auto'
  allow_shared: boolean
  min_available: number
  recovery_cron: string
  recovery_passes: number
  notify_quarantined: boolean
  notify_released: boolean
  emails: string[]
}

export interface IQQuarantine {
  id: number
  account_id: number
  account_name: string
  group_id: number
  group_name: string
  scope?: 'group' | 'account'
  affected_group_ids: number[]
  model_id: string
  prompt_id: number
  prompt_name: string
  schedule_id: number
  schedule_name: string
  source_run_id: number
  score: number
  baseline_score: number | null
  spare_count?: number
  status: 'active' | 'paused' | 'manual' | 'released' | 'observed'
  reason: string
  consecutive_passes: number
  recovery_passes: number
  recovery_cron: string
  next_run_at: string | null
  last_run_id: number | null
  last_score: number | null
  created_at: string
  released_at: string | null
  manual_override: boolean
  mail_status: 'pending' | 'sent' | 'retry' | 'failed' | 'unknown' | ''
  schedulable: boolean
  effective_schedulable: boolean
}

export interface IQQuarantineFilters {
  account_id?: number
  group_id?: number
  status?: IQQuarantine['status']
  page: number
  page_size: number
}

export interface IQScheduleInput {
  quarantine?: IQQuarantinePolicy
  name: string
  group_id: number
  prompt_id: number
  model_id: string
  cron_expression: string
  enabled: boolean
  publish_to_public: boolean
  max_results: number
}

export interface IQSchedule extends IQScheduleInput {
  active_quarantines?: number
  id: number
  last_status?: IQStatus | '' | null
  last_run_at?: string | null
  next_run_at?: string | null
  created_by?: number | null
  created_at?: string
  updated_at?: string
}

export interface IQScheduleFilters {
  group_id?: number
  enabled?: boolean
}

export interface IQGroupBatchRequest extends IQRunRequest {
  account_ids?: number[]
  top_n?: number
}

export interface IQGroupBatchResult {
  batch_id: string
  runs: IQRun[]
}

interface RunList {
  items: IQRun[]
  total: number
  page: number
  page_size: number
}

type StreamEvent = {
  type: 'start' | 'content' | 'thinking' | 'retry' | 'complete' | 'error'
  text?: string
  message?: string
  error?: string
  run_id?: number
  run?: IQRun
}

async function readRunStream(response: Response, onEvent: (event: StreamEvent) => void): Promise<IQRun> {
  if (!response.ok) {
    const payload = await response.json().catch(() => null)
    throw { status: response.status, message: payload?.message }
  }
  if (!response.body) throw {}
  const reader = response.body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''

  try {
    while (true) {
      const { done, value } = await reader.read()
      buffer += decoder.decode(value, { stream: !done })
      const frames = buffer.split(/\r?\n\r?\n/)
      buffer = frames.pop() ?? ''
      if (buffer.length > 2_000_000) throw {}
      if (done && buffer) frames.push(buffer)

      for (const frame of frames) {
        let type = ''
        const data: string[] = []
        for (const line of frame.split(/\r?\n/)) {
          if (line.startsWith('event:')) type = line.slice(6).trim()
          if (line.startsWith('data:')) data.push(line.slice(5).replace(/^ /, ''))
        }
        if (!data.length) continue
        const payload = JSON.parse(data.join('\n'))
        const event = { ...payload, type: type || payload.type } as StreamEvent
        onEvent(event)
        if ((event.type === 'complete' || event.type === 'error') && event.run) return event.run
        if (event.type === 'error') throw { message: event.message || event.error }
      }
      if (done) throw {}
    }
  } finally {
    await reader.cancel().catch(() => undefined)
    reader.releaseLock()
  }
}

async function streamRun(
  target: IQTargetType,
  id: number,
  request: IQRunRequest,
  onEvent: (event: StreamEvent) => void,
  signal: AbortSignal
) {
  const send = (token: string | null) => fetch(buildApiUrl(path + '/run/' + target), {
    method: 'POST',
    headers: {
      ...(token ? { Authorization: 'Bearer ' + token } : {}),
      Accept: 'text/event-stream',
      'Accept-Language': getLocale(),
      'Content-Type': 'application/json',
      [ADMIN_UI_REQUEST_HEADER]: '1'
    },
    signal,
    body: JSON.stringify({ ...request, [`${target}_id`]: id })
  })
  const token = localStorage.getItem('auth_token')
  let response = await send(token)
  if (response.status === 401 && localStorage.getItem('refresh_token')) {
    const refreshed = await refreshAuthTokens({ failedAccessToken: token })
    response = await send(refreshed.access_token)
  }
  return readRunStream(response, onEvent)
}

export const iqTestsAPI = {
  async listQuarantines(params: IQQuarantineFilters) {
    const { data } = await apiClient.get<{ items: IQQuarantine[] | null; total: number }>(path + '/quarantines', { params })
    return { ...data, items: data.items ?? [] }
  },
  async retest(id: number) {
    return (await apiClient.post<IQRun>(path + '/quarantines/' + id + '/retest')).data
  },
  async changeRetesting(id: number, action: 'pause' | 'resume') {
    await apiClient.patch(path + '/quarantines/' + id, { action })
  },
  async overrideAccount(id: number, action: 'release' | 'hold' | 'auto', groupId?: number) {
    const body = action === 'release' && groupId !== undefined ? { action, group_id: groupId } : { action }
    await apiClient.post(path + '/accounts/' + id + '/override', body)
  },
  async resendNotification(id: number) {
    await apiClient.post(path + '/quarantines/' + id + '/resend')
  },
  async testNotification(emails: string[], event: 'quarantined' | 'released') {
    await apiClient.post(path + '/notifications/test', { emails, event })
  },
  async getSettings() {
    return (await apiClient.get<IQSettings>(path + '/settings')).data
  },
  async updateSettings(settings: IQSettings) {
    return (await apiClient.put<IQSettings>(path + '/settings', settings)).data
  },
  async listPrompts() {
    const { data } = await apiClient.get<IQPrompt[] | null>(path + '/prompts')
    return data ?? []
  },
  async savePrompt(prompt: IQPromptInput, id?: number) {
    if (id) return (await apiClient.put<IQPrompt>(path + '/prompts/' + id, prompt)).data
    return (await apiClient.post<IQPrompt>(path + '/prompts', prompt)).data
  },
  async deletePrompt(id: number) {
    await apiClient.delete(path + '/prompts/' + id)
  },
  async listSchedules(filters: IQScheduleFilters = {}, signal?: AbortSignal) {
    const { data } = await apiClient.get<IQSchedule[] | null>(path + '/schedules', { params: filters, signal })
    return data ?? []
  },
  async saveSchedule(input: IQScheduleInput, id?: number) {
    if (id) return (await apiClient.put<IQSchedule>(path + '/schedules/' + id, input)).data
    return (await apiClient.post<IQSchedule>(path + '/schedules', input)).data
  },
  async deleteSchedule(id: number) {
    await apiClient.delete(path + '/schedules/' + id)
  },
  async runSchedule(id: number) {
    return (await apiClient.post<IQRun>(path + '/schedules/' + id + '/run')).data
  },
  runAccount(id: number, request: IQRunRequest, onEvent: (event: StreamEvent) => void, signal: AbortSignal) {
    return streamRun('account', id, request, onEvent, signal)
  },
  runGroup(id: number, request: IQRunRequest, onEvent: (event: StreamEvent) => void, signal: AbortSignal) {
    return streamRun('group', id, request, onEvent, signal)
  },
  async runGroupBatch(id: number, request: IQGroupBatchRequest, signal: AbortSignal) {
    return (await apiClient.post<IQGroupBatchResult>(path + '/run/group-batch', { ...request, group_id: id }, { signal })).data
  },
  async getBatchRuns(batchID: string, signal?: AbortSignal) {
    const { data } = await apiClient.get<IQRun[] | null>(path + '/batches/' + encodeURIComponent(batchID), { signal })
    return data ?? []
  },
  async listRuns(filters: IQRunFilters = {}, signal?: AbortSignal) {
    const { data } = await apiClient.get<RunList>(path + '/runs', { params: filters, signal })
    return { ...data, items: data.items ?? [] }
  },
  async getRun(id: number, signal?: AbortSignal) {
    return (await apiClient.get<IQRun>(path + '/runs/' + id, { signal })).data
  },
  async rejudgeRun(id: number) {
    return (await apiClient.post<IQRun>(path + '/runs/' + id + '/rejudge')).data
  },
  async getOverview(signal?: AbortSignal) {
    const { data } = await apiClient.get<IQGroupOverviewItem[] | null>(path + '/overview', { signal })
    return data ?? []
  },
  async reviewRun(id: number, review: IQReview) {
    return (await apiClient.patch<IQRun>(path + '/runs/' + id + '/review', review)).data
  },
  async deleteRun(id: number) {
    await apiClient.delete(path + '/runs/' + id)
  }
}
