import { apiClient } from '../client'

interface ClaudePoolSettingsFields {
  enabled: boolean
  api_url: string
  access_key: string
  cache_ttl_seconds: number
}

export interface ClaudePoolSettings extends ClaudePoolSettingsFields {
  secret_key_configured: boolean
  secret_key_masked: string
}

export interface UpdateClaudePoolSettings extends ClaudePoolSettingsFields {
  secret_key?: string
  clear_secret_key?: boolean
}

export type ClaudePoolCheckScope = 'balance' | 'nodes'

export interface ClaudePoolCheckResult {
  scope: ClaudePoolCheckScope
  ok: boolean
  duration_ms: number
  node_count?: number
  code?: string
  message?: string
  request_id?: string
  retry_after?: number
}

const basePath = '/admin/claude-pool'

export const claudePoolAPI = {
  async getSettings(): Promise<ClaudePoolSettings> {
    const { data } = await apiClient.get<ClaudePoolSettings>(`${basePath}/settings`)
    return data
  },
  async updateSettings(input: UpdateClaudePoolSettings): Promise<ClaudePoolSettings> {
    const { data } = await apiClient.put<ClaudePoolSettings>(`${basePath}/settings`, input)
    return data
  },
  async check(scope: ClaudePoolCheckScope): Promise<ClaudePoolCheckResult> {
    const { data } = await apiClient.post<ClaudePoolCheckResult>(`${basePath}/check`, { scope })
    return data
  }
}
