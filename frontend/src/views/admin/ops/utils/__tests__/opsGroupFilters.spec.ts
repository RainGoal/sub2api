import { describe, expect, it } from 'vitest'
import { buildOpsGroupParams } from '@/api/admin/ops'
import { resolveOpsGroupFilters } from '../opsGroupFilters'

const settings = {
  group_views: [{ id: 'core', name: 'Core', platform: 'openai', group_ids: [7, 2] }],
  default_group_view_id: 'core',
}

describe('Ops dashboard group filters', () => {
  it('applies the saved default only when the URL has no explicit group or platform filter', () => {
    expect(resolveOpsGroupFilters({ tr: '6h' }, settings)).toEqual({ platform: 'openai', groupIds: [2, 7] })
    expect(resolveOpsGroupFilters({ platform: '' }, settings)).toEqual({ platform: '', groupIds: [] })
    expect(resolveOpsGroupFilters({ platform: 'anthropic' }, settings)).toEqual({ platform: 'anthropic', groupIds: [] })
    expect(resolveOpsGroupFilters({ group_id: '4' }, settings)).toEqual({ platform: '', groupIds: [4] })
  })

  it('restores repeated and legacy IDs and serializes the canonical filter for the API', () => {
    const { groupIds } = resolveOpsGroupFilters({ group_id: '4', group_ids: ['7,4', '2,7,-2,2oops'] }, settings)
    expect(groupIds).toEqual([2, 4, 7])
    expect(buildOpsGroupParams(groupIds)).toEqual({ group_ids: '2,4,7' })
    expect(buildOpsGroupParams([4])).toEqual({ group_id: 4 })
    expect(buildOpsGroupParams(undefined, 4)).toEqual({ group_id: 4 })
  })
})
