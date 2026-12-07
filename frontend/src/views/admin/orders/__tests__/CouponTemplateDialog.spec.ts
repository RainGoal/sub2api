import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { AdminCouponTemplate } from '@/api/admin/coupons'
import CouponTemplateDialog from '../CouponTemplateDialog.vue'

const { createTemplate, updateTemplate, getPlans } = vi.hoisted(() => ({
  createTemplate: vi.fn(),
  updateTemplate: vi.fn(),
  getPlans: vi.fn(),
}))

vi.mock('@/api/admin/coupons', () => ({ adminCouponsAPI: { createTemplate, updateTemplate } }))
vi.mock('@/api/admin/payment', () => ({ adminPaymentAPI: { getPlans } }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key, locale: { value: 'en' } }),
}))

function mountDialog(template: AdminCouponTemplate | null = null) {
  return mount(CouponTemplateDialog, {
    props: { open: true, template },
    global: {
      plugins: [createPinia()],
      stubs: {
        BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' },
        Select: {
          props: ['modelValue', 'options', 'disabled'],
          emits: ['update:modelValue'],
          template: `
            <select :value="modelValue" :disabled="disabled" @change="$emit('update:modelValue', $event.target.value)">
              <option value="" />
              <option v-for="option in options" :key="option.value" :value="option.value" :disabled="option.disabled">{{ option.label }}</option>
            </select>
          `,
        },
      },
    },
  })
}

const issuedTemplate: AdminCouponTemplate = {
  id: 13,
  name: 'Original coupon',
  code: 'ORIGINAL',
  description: 'For subscribers',
  scope: 'subscription',
  plan_ids: [17],
  plan_names: ['Original plan'],
  discount_type: 'percent',
  discount_value: 20,
  max_discount_amount: 50,
  min_order_amount: 20,
  currency: 'USD',
  stack_with_recharge_bonus: false,
  stack_with_invoice: true,
  validity_type: 'fixed_range',
  valid_from: '2026-12-07T09:00:21.432+08:00',
  valid_until: '2026-12-08T12:30:07.123+08:00',
  valid_days: null,
  max_per_user: 1,
  status: 'active',
  issued_count: 1,
  available_count: 1,
  locked_count: 0,
  used_count: 0,
  revoked_count: 0,
  total_discount_by_currency: {},
  created_by: 1,
  created_at: '2026-12-07T06:00:00Z',
  updated_at: '2026-12-07T06:00:00Z',
}

describe('CouponTemplateDialog', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getPlans.mockResolvedValue({ data: [] })
    createTemplate.mockResolvedValue({})
    updateTemplate.mockResolvedValue({})
  })

  it('validates the discount and requires a concrete currency for amount rules', async () => {
    const wrapper = mountDialog()
    await wrapper.get('input[name="name"]').setValue('  Holiday offer  ')
    const discount = wrapper.get('input[name="discount_value"]')
    await discount.setValue('100')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.get('[role="alert"]').text()).toContain('invalidPercent')
    expect(createTemplate).not.toHaveBeenCalled()

    await discount.setValue('20')
    expect(wrapper.text()).toContain('percentPreview')
    const currency = wrapper.get<HTMLSelectElement>('select[aria-label="admin.coupons.template.currency"]')
    await currency.setValue('ANY')
    await wrapper.get('input[name="max_discount_amount"]').setValue(12.5)
    expect(wrapper.get<HTMLOptionElement>('option[value="ANY"]').element.disabled).toBe(true)
    await wrapper.get('form').trigger('submit')
    expect(wrapper.get('[role="alert"]').text()).toContain('invalidCurrency')
    expect(createTemplate).not.toHaveBeenCalled()

    await currency.setValue('USD')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(createTemplate).toHaveBeenCalledWith(expect.objectContaining({
      code: '', name: 'Holiday offer', currency: 'USD', discount_type: 'percent', discount_value: 20,
      max_discount_amount: 12.5, stack_with_recharge_bonus: false, stack_with_invoice: true,
    }))
  })

  it('shows only on-sale plans for a new coupon and submits the selected plan IDs', async () => {
    getPlans.mockResolvedValue({ data: [{ id: 21, name: 'On sale', for_sale: true }, { id: 22, name: 'Off sale', for_sale: false }] })
    const wrapper = mountDialog()
    await wrapper.get('select[aria-label="admin.coupons.template.scope"]').setValue('subscription')
    await flushPromises()
    expect(wrapper.text()).toContain('On sale')
    expect(wrapper.text()).not.toContain('Off sale')
    await wrapper.get('input[type="checkbox"]').setValue(true)
    await wrapper.get('input[name="name"]').setValue('Subscription offer')
    await wrapper.get('input[name="discount_value"]').setValue(15)
    await wrapper.get('form').trigger('submit')
    expect(createTemplate).toHaveBeenCalledWith(expect.objectContaining({ scope: 'subscription', plan_ids: [21] }))
  })

  it('locks issued rules and sends their exact original values while editing allowed fields', async () => {
    const wrapper = mountDialog(issuedTemplate)
    expect(wrapper.text()).toContain('rulesLocked')
    expect(wrapper.text()).toContain('Original plan')
    expect(wrapper.get<HTMLInputElement>('input[name="code"]').element.disabled).toBe(true)
    expect(wrapper.get('input[name="discount_value"]').element.closest('fieldset')?.disabled).toBe(true)
    expect(wrapper.get('input[name="valid_until"]').element.closest('fieldset')?.disabled).toBe(true)
    expect(getPlans).not.toHaveBeenCalled()
    await wrapper.get('input[name="name"]').setValue('Renamed coupon')
    await wrapper.get('textarea[name="description"]').setValue('Updated description')
    await wrapper.get('select[aria-label="common.status"]').setValue('disabled')
    await wrapper.get('input[name="max_per_user"]').setValue(3)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(updateTemplate).toHaveBeenCalledWith(13, expect.objectContaining({
      name: 'Renamed coupon', description: 'Updated description', status: 'disabled', max_per_user: 3,
      code: 'ORIGINAL', plan_ids: [17], discount_value: 20, currency: 'USD',
      valid_from: issuedTemplate.valid_from, valid_until: issuedTemplate.valid_until,
    }))
  })
})
