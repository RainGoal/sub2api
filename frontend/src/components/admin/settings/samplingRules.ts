import type { SamplingRule } from '@/api/admin/settings'

// Keep an empty, incomplete selection distinct from the API's all-groups scope.
export interface SamplingRuleDraft extends SamplingRule {
  allGroups: boolean
}

export function samplingRuleDraft(rule: SamplingRule): SamplingRuleDraft {
  return { ...rule, group_ids: rule.group_ids ?? [], allGroups: !rule.group_ids?.length }
}

export function samplingRulePayload(rule: SamplingRuleDraft): SamplingRule {
  return {
    model: rule.model.trim(),
    group_ids: rule.allGroups ? [] : [...rule.group_ids],
    remove: [...rule.remove]
  }
}

export function samplingRuleIssue(rule: SamplingRuleDraft) {
  const model = rule.model.trim()
  if (!model || /\s|\*(?!$)/.test(model) || new TextEncoder().encode(model).length > 256) {
    return 'admin.settings.rectifier.invalidModel'
  }
  if (!rule.remove.length) return 'admin.settings.rectifier.chooseParameter'
  if (!rule.allGroups && !rule.group_ids.length) return 'admin.settings.rectifier.chooseGroup'
  return ''
}
