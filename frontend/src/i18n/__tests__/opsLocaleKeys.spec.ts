import { describe, expect, it } from 'vitest'
import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'

function flattenKeys(obj: Record<string, any>, prefix = ''): string[] {
  const keys: string[] = []
  for (const [k, v] of Object.entries(obj)) {
    const fullKey = prefix ? `${prefix}.${k}` : k
    if (typeof v === 'object' && v !== null && !Array.isArray(v)) {
      keys.push(...flattenKeys(v, fullKey))
    } else {
      keys.push(fullKey)
    }
  }
  return keys
}

describe('ops locale key completeness', () => {
  const requiredKeys = [
    'admin.ops.result',
    'admin.ops.timeRange.custom',
    'admin.ops.customTimeRange.startTime',
    'admin.ops.customTimeRange.endTime',
    'admin.ops.errorDetail.upstreamStatus',
    'admin.ops.errorDetail.rootCause',
    'admin.ops.errorDetail.diagnosticPayloads',
    'admin.ops.errorDetail.payloads.client',
    'admin.ops.errorDetail.payloads.upstream_message',
    'admin.ops.errorDetail.payloads.upstream_detail',
    'admin.ops.errorDetail.payloads.upstream_events',
    'admin.ops.groupHealth.title',
    'admin.ops.groupHealth.group',
    'admin.ops.groupHealth.availability',
    'admin.ops.groupHealth.slaTraffic',
    'admin.ops.groupHealth.impact',
    'admin.ops.groupHealth.impactHint',
    'admin.ops.groupHealth.percentagePoints',
    'admin.ops.groupHealth.errorShare',
    'admin.ops.groupHealth.upstream',
    'admin.ops.groupHealth.upstreamOther',
    'admin.ops.groupHealth.watchGroup',
    'admin.ops.groupHealth.errorDetails',
    'admin.ops.groupHealth.search',
    'admin.ops.groupHealth.onlyAbnormal',
    'admin.ops.groupHealth.onlyPinned',
    'admin.ops.groupHealth.minRequests',
    'admin.ops.groupHealth.sortBy',
    'admin.ops.groupHealth.sort.drag',
    'admin.ops.groupHealth.sort.sla',
    'admin.ops.groupHealth.sort.errors',
    'admin.ops.groupHealth.sort.requests',
    'admin.ops.groupHealth.sort.pinned',
    'admin.ops.groupHealth.lowSample',
    'admin.ops.groupHealth.empty',
    'admin.ops.groupHealth.noMatches',
    'admin.ops.groupHealth.failedToLoad',
    'admin.ops.groupHealth.retry',
    'admin.ops.groupViews.title',
    'admin.ops.groupViews.default',
    'admin.ops.groupViews.manage',
    'admin.ops.groupViews.saveCurrent',
    'admin.ops.groupViews.create',
    'admin.ops.groupViews.empty',
    'admin.ops.groupViews.allGroups',
    'admin.ops.groupViews.groups',
    'admin.ops.groupViews.selectedGroups',
    'admin.ops.groupViews.searchGroups',
    'admin.ops.groupViews.selectMatches',
    'admin.ops.groupViews.groupsLoadFailed',
    'admin.ops.groupViews.groupLimit',
    'admin.ops.groupViews.nameLimit',
    'admin.ops.groupViews.viewLimit',
    'admin.ops.groupViews.setDefault',
    'admin.ops.groupViews.unsetDefault',
    'admin.ops.groupViews.failedToLoad',
    'admin.ops.groupViews.settingsError',
  ]

  for (const key of requiredKeys) {
    it(`en locale has ${key}`, () => {
      const enKeys = flattenKeys(en)
      expect(enKeys).toContain(key)
    })
  }

  for (const key of requiredKeys) {
    it(`zh locale has ${key}`, () => {
      const zhKeys = flattenKeys(zh)
      expect(zhKeys).toContain(key)
    })
  }
})

describe('groups locale key completeness', () => {
  it('en locale has admin.groups.failedToSave', () => {
    const enKeys = flattenKeys(en)
    expect(enKeys).toContain('admin.groups.failedToSave')
  })

  const webSearchPricingKeys = [
    'admin.groups.webSearchPricing.title',
    'admin.groups.webSearchPricing.pricePerCall',
    'admin.groups.webSearchPricing.pricePerCallHint',
    'admin.groups.webSearchPricing.finalPricePreview',
  ]

  for (const key of webSearchPricingKeys) {
    it(`en and zh locales both have ${key}`, () => {
      expect(flattenKeys(en)).toContain(key)
      expect(flattenKeys(zh)).toContain(key)
    })
  }
})
