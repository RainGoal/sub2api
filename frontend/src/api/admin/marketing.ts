import { apiClient } from '../client'
import type { CommunityLocalizedText as Text, PaginatedResponse } from '@/types'

export type Target = { type: 'community' } | { type: 'internal' | 'external', url: string }
export interface Region {
  id: string
  type: 'button' | 'qr' | 'hotspot'
  x: number
  y: number
  w: number
  h: number
  label?: Text
  action: Target
}
export interface Layout {
  width: number
  height: number
  radius: number
  asset_id: number | null
  elements: Region[]
  image_action: Target | null
}
export const templates = ['ticket', 'poster', 'image_text', 'notice', 'custom', 'cutout'] as const
export type Template = typeof templates[number]
export interface Creative {
  card?: { title: Text, summary: Text, asset_id: number | null }
  template: Template
  title: Text
  body: Text
  desktop: Layout
  mobile: Layout
  mask_opacity: number
  animation: 'none' | 'fade' | 'scale' | 'slide'
}
export interface CampaignInput {
  name: string
  priority: number
  starts_at: string | null
  ends_at: string | null
  audience: {
    type: 'all' | 'new' | 'registered_range'
    registered_from: string | null
    registered_to: string | null
    allowlist_enabled: boolean
    allow_user_ids: number[]
    exclude_user_ids: number[]
  }
  trigger: { type: 'first_entry' | 'login' | 'page', paths: string[], delay_ms: number }
  frequency: { type: 'once' | 'daily' | 'interval', interval_days: number | null, max_impressions: number | null }
  creative: Creative
}
export const statuses = ['draft', 'scheduled', 'active', 'paused', 'ended'] as const
export type Operation = 'publish' | 'pause' | 'end' | 'delete'
export interface Campaign extends CampaignInput {
  id: number
  version: number
  status: typeof statuses[number]
  created_at: string
  updated_at: string
}
export interface Account { id: number, email: string }
export interface Resolution {
  users: Account[]
  errors: { identifier: string, reason: 'invalid' | 'not_found' }[]
}
export interface Metrics {
  impressions: number
  clicks: number
  closes: number
  impression_users: number
  click_users: number
  close_users: number
  click_rate: number
  close_rate: number
}
export interface Stats { summary: Metrics, daily: (Metrics & { date: string })[] }
export interface Simulation { eligible: boolean, reason: string, creative: Creative | null }

const base = '/admin/marketing'
const campaigns = base + '/campaigns'
const data = <T>({ data }: { data: T }) => data

export const marketing = {
  list: (page: number, search = '', status = '') =>
    apiClient.get<PaginatedResponse<Campaign>>(campaigns, {
      params: { page, page_size: 20, search: search || undefined, status: status || undefined }
    }).then(data),
  get: (id: number) => apiClient.get<Campaign>(campaigns + '/' + id).then(data),
  save: (config: CampaignInput, source?: Campaign) => source
    ? apiClient.put<Campaign>(campaigns + '/' + source.id, { ...config, version: source.version }).then(data)
    : apiClient.post<Campaign>(campaigns, config).then(data),
  status: ({ id, version }: Campaign, action: Operation) =>
    apiClient.post<Campaign>(campaigns + '/' + id + '/status', { action, version }).then(data),
  copy: ({ id, version }: Campaign, name: string) =>
    apiClient.post<Campaign>(campaigns + '/' + id + '/copy', { name, version }).then(data),
  resolve: (identifiers: string[]) =>
    apiClient.post<Resolution>(base + '/resolve-users', { identifiers }).then(data),
  optOuts: (page: number, search: string) =>
    apiClient.get<PaginatedResponse<Account>>(base + '/opt-outs', { params: { page, page_size: 20, search } }).then(data),
  setOptOut: (user_ids: number[], marketing_opt_out: boolean) =>
    apiClient.put<{ user_ids: number[], marketing_opt_out: boolean }>(base + '/opt-outs', { user_ids, marketing_opt_out }).then(data),
  simulate: (input: { user_id: number, campaign_id: number | null, config: CampaignInput, at: string, path: string, login: boolean }) =>
    apiClient.post<Simulation>(base + '/simulate', input).then(data),
  stats: (id: number, from: string, to: string) =>
    apiClient.get<Stats>(campaigns + '/' + id + '/stats', { params: { from, to } }).then(data),
  asset: (id: number) => apiClient.get<Blob>(base + '/assets/' + id, { responseType: 'blob' }).then(data),
  upload(file: File) {
    const form = new FormData()
    form.append('file', file)
    return apiClient.post<{ id: number, width: number, height: number, mime_type: string, size_bytes: number }>(
      base + '/assets', form, { headers: { 'Content-Type': 'multipart/form-data' } }
    ).then(data)
  }
}

export function marketingError(error: unknown, t: (key: string) => string) {
  const { status, metadata } = (error ?? {}) as { status?: number, metadata?: { field?: string } }
  const key = status === 403 ? 'forbidden' : status === 409 ? 'conflict'
    : status === 413 || status === 415 ? 'badAsset' : status === 400 ? 'invalid'
    : status === 429 ? 'limited' : 'unavailable'
  return [t('marketing.' + key), metadata?.field].filter(Boolean).join(' · ')
}
