import type { CipherRecoveryMode, CipherRecoverySettings } from '@/api/admin/settings'

export const modes: CipherRecoveryMode[] = ['off', 'observe', 'protect', 'restore', 'single', 'multiple', 'mixed']
export const downgrades = (mode: CipherRecoveryMode) => modes.indexOf(mode) >= modes.indexOf('single')

export function copyRecovery(value?: CipherRecoverySettings): CipherRecoverySettings {
  return {
    mode: value?.mode ?? 'off',
    group_ids: [...(value?.group_ids ?? [])],
    api_key_ids: [...(value?.api_key_ids ?? [])],
    allow_empty_summary: value?.allow_empty_summary ?? false,
    targets: (value?.targets ?? []).map(({ account_id, model, store }) => ({ account_id, model, store }))
  }
}

function validID(id: number) {
  return Number.isSafeInteger(id) && id > 0
}

export function parseIDs(text: string) {
  const values = text.trim() ? text.trim().split(/[\s,，]+/) : []
  if (values.some(id => !/^[1-9]\d*$/.test(id))) return null
  return [...new Set(values.map(Number))]
}

export function validRecovery(config: CipherRecoverySettings) {
  if (!config || !modes.includes(config.mode) || typeof config.allow_empty_summary !== 'boolean') return false
  if (![config.group_ids, config.api_key_ids].every(ids => Array.isArray(ids) && ids.every(validID) &&
    new Set(ids).size === ids.length)) return false
  if (config.mode !== 'off' && !config.group_ids.length) return false
  if (!Array.isArray(config.targets) || (downgrades(config.mode) ? !config.targets.length : config.allow_empty_summary)) return false
  const seen = new Set<string>()
  return config.targets.every(target => {
    if (!target || !validID(target.account_id) || typeof target.model !== 'string' || !target.model ||
      target.model.length > 256 || /[\s*]/.test(target.model) || !['true', 'false', 'unset'].includes(target.store)) return false
    const id = JSON.stringify([target.account_id, target.model, target.store])
    if (seen.has(id)) return false
    seen.add(id)
    return true
  })
}
