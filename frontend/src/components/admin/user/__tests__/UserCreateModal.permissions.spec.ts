import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import UserCreateModal from '../UserCreateModal.vue'

const { create } = vi.hoisted(() => ({ create: vi.fn().mockResolvedValue({}) }))
vi.mock('@/api/admin', () => ({ adminAPI: { users: { create } } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({ t: (key: string) => key })
}))

describe('user creation permissions', () => {
  it('grants the nodes permission when selecting sensitive balance access', async () => {
    const nodes = 'claude_pool:nodes'
    const balance = 'claude_pool:balance'
    const wrapper = mount(UserCreateModal, {
      props: {
        show: true,
        permissionsUnavailable: false,
        permissionOptions: [
          { code: nodes, module: 'claude_pool', requires: [], label: 'Nodes', moduleLabel: 'Claude Pool' },
          { code: balance, module: 'claude_pool', requires: [nodes], label: 'Balance', moduleLabel: 'Claude Pool', sensitiveHint: 'Exposes upstream balance.' }
        ]
      },
      global: {
        stubs: {
          BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' },
          Icon: true,
          TotpStepUpDialog: true
        }
      }
    })

    const nodesInput = wrapper.get<HTMLInputElement>(`input[value="${nodes}"]`)
    await wrapper.get(`input[value="${balance}"]`).setValue(true)
    expect(nodesInput.element.checked).toBe(true)
    expect(nodesInput.element.disabled).toBe(true)
    expect(wrapper.text()).toContain('Exposes upstream balance.')

    await wrapper.get('input[type="email"]').setValue('observer@example.test')
    await wrapper.get('input[type="text"]').setValue('test-password')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    const submitted = create.mock.lastCall?.[0]
    expect(submitted).toMatchObject({ email: 'observer@example.test' })
    expect(submitted.permissions).toEqual(expect.arrayContaining([balance, nodes]))
    expect(submitted.permissions).toHaveLength(2)

    await wrapper.get(`input[value="${balance}"]`).setValue(false)
    expect(nodesInput.element.disabled).toBe(false)
    expect(nodesInput.element.checked).toBe(true)
    wrapper.unmount()
  })
})
