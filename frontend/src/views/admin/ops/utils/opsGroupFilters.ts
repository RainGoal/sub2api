import type { LocationQuery } from 'vue-router'
import type { OpsGroupViewsSettings } from '@/api/admin/ops'

export function normalizeOpsGroupIds(ids: readonly number[]): number[] {
  return [...new Set(ids.filter((id) => Number.isSafeInteger(id) && id > 0))].sort((a, b) => a - b)
}

function parseGroupIds(raw: LocationQuery[string] | undefined): number[] {
  const values = Array.isArray(raw) ? raw : [raw]
  return normalizeOpsGroupIds(values.flatMap((value) => (value ?? '').split(',').map((id) => {
    const trimmed = id.trim()
    return /^\d+$/.test(trimmed) ? Number(trimmed) : 0
  })))
}

export function resolveOpsGroupFilters(query: LocationQuery, settings?: OpsGroupViewsSettings): { platform: string; groupIds: number[] } {
  if ('platform' in query || 'group_id' in query || 'group_ids' in query) {
    const platform = Array.isArray(query.platform) ? query.platform[0] : query.platform
    return {
      platform: platform?.trim() ?? '',
      groupIds: normalizeOpsGroupIds([...parseGroupIds(query.group_id), ...parseGroupIds(query.group_ids)])
    }
  }
  const view = settings?.group_views?.find((candidate) => candidate.id === settings.default_group_view_id)
  return { platform: view?.platform ?? '', groupIds: normalizeOpsGroupIds(view?.group_ids ?? []) }
}
