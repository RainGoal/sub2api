import { describe, expect, it } from 'vitest'

import en from '../locales/en'
import zh from '../locales/zh'

describe('OpenAI Fast/Flex policy locale keys', () => {
  it('exposes user scope copy at the runtime zh path', () => {
    expect(zh.admin.settings.openaiFastPolicy).toMatchObject({
      userIds: '指定用户',
      userIdsHint: expect.stringContaining('同时指定账号与用户的规则优先'),
      accountIds: '指定上游账号',
      accountIdFallback: '账号 #{id}',
      actionForceUltrafast: '强制设置 Ultrafast',
      summaryBillingMultiplier: '计费 {multiplier}×',
      userSearchPlaceholder: '输入用户邮箱搜索',
      userSearchEmpty: '未找到匹配用户',
      userDeleted: '（已删除）',
      userIdFallback: '用户 #{id}',
      removeUser: '移除用户'
    })
  })

  it('exposes user scope copy at the runtime en path', () => {
    expect(en.admin.settings.openaiFastPolicy).toMatchObject({
      userIds: 'Specific users',
      userIdsHint: expect.stringContaining('Rules scoped to both accounts and users come first'),
      accountIds: 'Specific upstream accounts',
      accountIdFallback: 'Account #{id}',
      actionForceUltrafast: 'Force Ultrafast',
      summaryBillingMultiplier: 'Bill at {multiplier}×',
      userSearchPlaceholder: 'Search by user email',
      userSearchEmpty: 'No matching users found',
      userDeleted: '(deleted)',
      userIdFallback: 'User #{id}',
      removeUser: 'Remove user'
    })
  })

  it('describes target and other-model actions without whitelist terminology', () => {
    expect(zh.admin.settings.openaiFastPolicy).toMatchObject({
      tierAll: '全部 tier 值',
      tierUltrafast: 'ultrafast',
      tierMissing: '省略 tier',
      modelWhitelist: '目标模型',
      fallbackAction: '其他模型处理方式',
      summaryTargetModels: '目标模型',
      summaryOtherModels: '其他模型'
    })
    expect(zh.admin.settings.openaiFastPolicy.modelWhitelistHint).toContain(
      '留空时“处理方式”应用于全部模型'
    )
    expect(zh.admin.settings.openaiFastPolicy.modelWhitelistHint).not.toContain('白名单')

    expect(en.admin.settings.openaiFastPolicy).toMatchObject({
      tierAll: 'All tier values',
      tierUltrafast: 'ultrafast',
      tierMissing: 'Omitted tier',
      modelWhitelist: 'Target models',
      fallbackAction: 'Other models action',
      summaryTargetModels: 'Target models',
      summaryOtherModels: 'Other models'
    })
    expect(en.admin.settings.openaiFastPolicy.modelWhitelistHint).toContain(
      'Leave empty to apply Action to all models'
    )
    expect(en.admin.settings.openaiFastPolicy.modelWhitelistHint).not.toContain('whitelist')
  })
})
