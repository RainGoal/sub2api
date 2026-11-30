import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ClaudePoolSettingsCard from '../ClaudePoolSettingsCard.vue'

const { getSettings, updateSettings, check } = vi.hoisted(() => ({
  getSettings: vi.fn(), updateSettings: vi.fn(), check: vi.fn()
}))
vi.mock('@/api/admin/claudePool', () => ({ claudePoolAPI: { getSettings, updateSettings, check } }))
vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (key: string, params?: Record<string, number>) => params ? `${key} ${JSON.stringify(params)}` : key })
}))

const config = {
  enabled: false, api_url: 'https://op.privapi.cc', access_key: 'gwak_000000000000000000000001',
  cache_ttl_seconds: 30, secret_key_configured: true, secret_key_masked: 'gwsk_••••••••'
}

const button = (wrapper: ReturnType<typeof mount<typeof ClaudePoolSettingsCard>>, key: string) =>
  wrapper.findAll('button').find(item => item.text() === `admin.claudePoolSettings.${key}`)!

describe('Claude Pool settings', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    getSettings.mockResolvedValue(config)
  })

  it('loads when activated and saves a blank SK without replacing the masked key', async () => {
    const wrapper = mount(ClaudePoolSettingsCard, { props: { active: false } })
    expect(getSettings).not.toHaveBeenCalled()
    await wrapper.setProps({ active: true })
    await flushPromises()

    const secret = wrapper.get<HTMLInputElement>('input[type="password"]')
    expect(secret.element.value).toBe('')
    expect(secret.attributes('placeholder')).toBe(config.secret_key_masked)
    await wrapper.get('#claude-pool-ttl').setValue(60)
    expect(button(wrapper, 'checkNodes').attributes()).toHaveProperty('disabled')
    updateSettings.mockResolvedValue({ ...config, cache_ttl_seconds: 60 })
    await button(wrapper, 'save').trigger('click')
    await flushPromises()

    expect(updateSettings).toHaveBeenCalledWith({
      enabled: false, api_url: config.api_url, access_key: config.access_key, cache_ttl_seconds: 60
    })
    expect(secret.attributes('placeholder')).toBe(config.secret_key_masked)
    expect(wrapper.text()).toContain('admin.claudePoolSettings.saved')
  })

  it('treats a whitespace-only SK as blank when checking for changes and saving', async () => {
    const wrapper = mount(ClaudePoolSettingsCard, { props: { active: true } })
    await flushPromises()
    await wrapper.get('input[type="password"]').setValue('  \t  ')

    expect(button(wrapper, 'save').attributes()).toHaveProperty('disabled')
    expect(button(wrapper, 'checkBalance').attributes()).not.toHaveProperty('disabled')
    await wrapper.get('#claude-pool-ttl').setValue(60)
    updateSettings.mockResolvedValue({ ...config, cache_ttl_seconds: 60 })
    await button(wrapper, 'save').trigger('click')
    await flushPromises()

    expect(updateSettings.mock.lastCall?.[0]).not.toHaveProperty('secret_key')
    expect(wrapper.get('input[type="password"]').attributes('placeholder')).toBe(config.secret_key_masked)
  })

  it('sends the trimmed SK when it has leading or trailing whitespace', async () => {
    const wrapper = mount(ClaudePoolSettingsCard, { props: { active: true } })
    await flushPromises()
    const key = `gwsk_${'A'.repeat(43)}`
    await wrapper.get('input[type="password"]').setValue(`  ${key} \t`)
    updateSettings.mockResolvedValue(config)
    await button(wrapper, 'save').trigger('click')
    await flushPromises()

    expect(updateSettings.mock.lastCall?.[0]).toHaveProperty('secret_key', key)
  })

  it('explicitly clears a configured SK without sending any text typed in the SK field', async () => {
    const wrapper = mount(ClaudePoolSettingsCard, { props: { active: true } })
    await flushPromises()
    await wrapper.get('input[type="password"]').setValue('test-draft')
    await wrapper.get('input[type="checkbox"]').setValue(true)
    expect(wrapper.get('input[type="password"]').attributes()).toHaveProperty('disabled')
    updateSettings.mockResolvedValue({ ...config, secret_key_configured: false, secret_key_masked: '' })

    await button(wrapper, 'save').trigger('click')
    await flushPromises()

    expect(updateSettings.mock.lastCall?.[0]).toHaveProperty('clear_secret_key', true)
    expect(updateSettings.mock.lastCall?.[0]).not.toHaveProperty('secret_key')
    expect(wrapper.find('input[type="checkbox"]').exists()).toBe(false)
  })

  it('shows both successful node counts and structured balance check failures', async () => {
    const wrapper = mount(ClaudePoolSettingsCard, { props: { active: true } })
    await flushPromises()
    check.mockResolvedValueOnce({ scope: 'nodes', ok: true, node_count: 0, duration_ms: 34 })
    await button(wrapper, 'checkNodes').trigger('click')
    await flushPromises()

    expect(check).toHaveBeenLastCalledWith('nodes')
    expect(wrapper.text()).toContain('admin.claudePoolSettings.nodesOk {"count":0,"duration":34}')

    check.mockResolvedValueOnce({ scope: 'balance', ok: false, duration_ms: 3, code: 'RATE_LIMITED', request_id: 'request-42', retry_after: 20 })
    await button(wrapper, 'checkBalance').trigger('click')
    await flushPromises()

    expect(check).toHaveBeenLastCalledWith('balance')
    const status = wrapper.get('[role="status"]').text()
    expect(status).toContain('RATE_LIMITED')
    expect(status).toContain('request-42')
    expect(status).toContain('20')
  })
})
