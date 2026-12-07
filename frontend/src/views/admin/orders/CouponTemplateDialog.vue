<template>
  <BaseDialog
    :show="open"
    :title="t(template ? 'admin.coupons.template.edit' : 'admin.coupons.template.create')"
    :close-on-escape="!saving"
    :show-close-button="!saving"
    width="wide"
    @close="emit('close')"
  >
    <form :id="formId" class="space-y-5" novalidate @submit.prevent="save">
      <p v-if="rulesLocked" class="rounded-lg bg-amber-50 px-3 py-2 text-sm text-amber-900 dark:bg-amber-900/25 dark:text-amber-200">
        {{ t('admin.coupons.template.rulesLocked') }}
      </p>
      <section class="space-y-3">
        <h4 class="section-heading">{{ t('admin.coupons.template.basics') }}</h4>
        <div class="grid gap-3 sm:grid-cols-2">
          <label>
            <span class="input-label">{{ t('common.name') }}</span>
            <input v-model="form.name" name="name" type="text" class="input" required :disabled="saving" />
          </label>
          <label>
            <span class="input-label">{{ t('admin.coupons.template.code') }}</span>
            <input v-model="form.code" name="code" type="text" class="input" :disabled="saving || rulesLocked"
              :placeholder="template?.code ?? t('admin.coupons.template.autoCode')" />
          </label>
        </div>
        <label class="block">
          <span class="input-label">{{ t('admin.coupons.template.description') }}</span>
          <textarea v-model="form.description" name="description" class="input" rows="2" :disabled="saving" />
        </label>
        <div>
          <label class="input-label" :for="`${formId}-status`">{{ t('common.status') }}</label>
          <Select :id="`${formId}-status`" v-model="form.status" :options="statusOptions" :disabled="saving"
            :aria-label="t('common.status')" />
        </div>
      </section>

      <fieldset class="min-w-0 space-y-3 border-t border-gray-200 pt-4 disabled:opacity-60 dark:border-dark-700" :disabled="saving || rulesLocked">
        <h4 class="section-heading">{{ t('admin.coupons.template.scope') }}</h4>
        <Select v-model="form.scope" :options="scopeOptions" :disabled="saving || rulesLocked"
          :aria-label="t('admin.coupons.template.scope')" />
        <div v-if="form.scope === 'subscription'" class="space-y-2">
          <p class="input-hint">{{ t('admin.coupons.template.plansHint') }}</p>
          <p v-if="plansLoading" class="input-hint" role="status">{{ t('common.loading') }}</p>
          <div v-else-if="plansError" class="flex flex-wrap items-center gap-2" role="alert">
            <span class="text-sm text-red-700 dark:text-red-400">{{ plansError }}</span>
            <button type="button" class="btn btn-secondary text-xs" @click="planReload++">{{ t('admin.coupons.template.retry') }}</button>
          </div>
          <p v-else-if="!shownPlans.length && !rulesLocked" class="input-hint">{{ t('admin.coupons.template.noPlans') }}</p>
          <div v-if="shownPlans.length" class="grid max-h-40 gap-2 overflow-y-auto rounded-lg border border-gray-200 p-3 sm:grid-cols-2 dark:border-dark-700">
            <label v-for="plan in shownPlans" :key="plan.id" class="flex min-w-0 items-start gap-2 text-sm text-gray-800 dark:text-gray-200">
              <input v-model="form.planIds" type="checkbox" :value="plan.id" class="mt-0.5 rounded" />
              <span class="break-words">{{ plan.name }}</span>
            </label>
          </div>
        </div>
      </fieldset>
      <fieldset class="min-w-0 space-y-3 border-t border-gray-200 pt-4 disabled:opacity-60 dark:border-dark-700" :disabled="saving || rulesLocked">
        <h4 class="section-heading">{{ t('admin.coupons.template.discountRules') }}</h4>
        <div class="grid gap-3 sm:grid-cols-2">
          <div>
            <label class="input-label" :for="`${formId}-discount-type`">{{ t('admin.coupons.template.discountType') }}</label>
            <Select :id="`${formId}-discount-type`" v-model="form.discountType" :options="discountOptions"
              :disabled="saving || rulesLocked" :aria-label="t('admin.coupons.template.discountType')" />
          </div>
          <label>
            <span class="input-label">{{ t(form.discountType === 'percent' ? 'admin.coupons.template.percentValue' : 'admin.coupons.template.fixedValue') }}</span>
            <input v-model.number="form.discountValue" name="discount_value" type="number" class="input" required min="0.01" step="0.01"
              :max="form.discountType === 'percent' ? 99.99 : undefined" />
            <span v-if="percentPreview" class="mt-1 block text-xs font-medium text-primary-700 dark:text-primary-300">{{ percentPreview }}</span>
          </label>
          <label>
            <span class="input-label">{{ t('admin.coupons.template.minimumOrder') }}</span>
            <input v-model.number="form.minimum" name="min_order_amount" type="number" class="input" min="0" step="0.01" />
          </label>
          <label>
            <span class="input-label">{{ t('admin.coupons.template.maximumDiscount') }}</span>
            <input v-model.number="form.maximum" name="max_discount_amount" type="number" class="input" min="0" step="0.01" />
          </label>
          <div class="sm:col-span-2">
            <label class="input-label" :for="`${formId}-currency`">{{ t('admin.coupons.template.currency') }}</label>
            <Select :id="`${formId}-currency`" v-model="form.currency" :options="currencyOptions" :disabled="saving || rulesLocked"
              :placeholder="t('admin.coupons.template.currencyPlaceholder')"
              :aria-label="t('admin.coupons.template.currency')" :aria-describedby="hasCurrencyConstraint ? `${formId}-currency-hint` : undefined" />
            <p v-if="hasCurrencyConstraint" :id="`${formId}-currency-hint`" class="input-hint">{{ t('admin.coupons.template.concreteCurrency') }}</p>
          </div>
        </div>
      </fieldset>

      <fieldset class="min-w-0 space-y-3 border-t border-gray-200 pt-4 disabled:opacity-60 dark:border-dark-700" :disabled="saving || rulesLocked">
        <h4 class="section-heading">{{ t('admin.coupons.template.stacking') }}</h4>
        <div class="flex flex-wrap gap-x-6 gap-y-3">
          <div class="flex items-center gap-2">
            <Toggle :id="`${formId}-recharge-bonus`" v-model="form.stackWithRechargeBonus" :disabled="saving || rulesLocked" />
            <label class="text-sm" :for="`${formId}-recharge-bonus`">{{ t('admin.coupons.template.stackWithRechargeBonus') }}</label>
          </div>
          <div class="flex items-center gap-2">
            <Toggle :id="`${formId}-invoice`" v-model="form.stackWithInvoice" :disabled="saving || rulesLocked" />
            <label class="text-sm" :for="`${formId}-invoice`">{{ t('admin.coupons.template.stackWithInvoice') }}</label>
          </div>
        </div>
      </fieldset>

      <section class="space-y-3 border-t border-gray-200 pt-4 dark:border-dark-700">
        <h4 class="section-heading">{{ t('admin.coupons.template.validityAndLimits') }}</h4>
        <fieldset class="min-w-0 space-y-3 disabled:opacity-60" :disabled="saving || rulesLocked">
          <Select v-model="form.validityType" :options="validityOptions" :disabled="saving || rulesLocked"
            :aria-label="t('admin.coupons.template.validity')" />
          <template v-if="form.validityType === 'fixed_range'">
            <p class="input-hint">{{ t('admin.coupons.template.fixedRangeHint') }}</p>
            <div class="grid gap-3 sm:grid-cols-2">
              <label class="min-w-0"><span class="input-label">{{ t('admin.coupons.template.validFrom') }}</span>
                <input v-model="form.validFrom" name="valid_from" type="datetime-local" class="input" />
              </label>
              <label class="min-w-0"><span class="input-label">{{ t('admin.coupons.template.validUntil') }}</span>
                <input v-model="form.validUntil" name="valid_until" type="datetime-local" class="input" />
              </label>
            </div>
          </template>
          <label v-else class="block">
            <span class="input-label">{{ t('admin.coupons.template.validDays') }}</span>
            <input v-model.number="form.validDays" name="valid_days" type="number" class="input" required min="1" max="3650" step="1" />
          </label>
        </fieldset>
        <label class="block">
          <span class="input-label">{{ t('admin.coupons.template.maxPerUser') }}</span>
          <input v-model.number="form.maxPerUser" name="max_per_user" type="number" class="input" required min="1" max="100" step="1" :disabled="saving" />
        </label>
      </section>
    </form>
    <template #footer>
      <p v-if="saveError" class="mb-2 text-sm text-red-700 dark:text-red-400" role="alert">{{ saveError }}</p>
      <div class="flex flex-wrap justify-end gap-2">
        <button type="button" class="btn btn-secondary" :disabled="saving" @click="emit('close')">{{ t('common.cancel') }}</button>
        <button type="submit" :form="formId" class="btn btn-primary" :disabled="saving">{{ t(saving ? 'common.saving' : 'common.save') }}</button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminCouponsAPI } from '@/api/admin/coupons'
import type {
  AdminCouponTemplate, CouponCurrency, CouponDiscountType, CouponScope, CouponTemplateInput,
  CouponTemplateStatus, CouponValidityType
} from '@/api/admin/coupons'
import { adminPaymentAPI } from '@/api/admin/payment'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import { useAppStore } from '@/stores/app'
import type { SubscriptionPlan } from '@/types/payment'
import { extractApiErrorCode, extractApiErrorMessage } from '@/utils/apiError'
import { formatDateTimeLocalInput, parseDateTimeLocalInput } from '@/utils/format'

const props = defineProps<{ open: boolean; template: AdminCouponTemplate | null }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const { t, locale } = useI18n()
const appStore = useAppStore()
const formId = `coupon-template-${useId()}`
const saving = ref(false)
const saveError = ref('')
const plans = ref<SubscriptionPlan[]>([])
const plansLoading = ref(false)
const plansError = ref('')
const planReload = ref(0)
const rulesLocked = computed(() => (props.template?.issued_count ?? 0) > 0)

type NumberField = number | ''

const defaults = {
  name: '',
  code: '',
  description: '',
  scope: 'all' as CouponScope,
  planIds: [] as number[],
  discountType: 'percent' as CouponDiscountType,
  discountValue: '' as NumberField,
  minimum: '' as NumberField,
  maximum: '' as NumberField,
  currency: 'CNY' as CouponCurrency | null,
  stackWithRechargeBonus: false,
  stackWithInvoice: true,
  validityType: 'fixed_range' as CouponValidityType,
  validFrom: '',
  validUntil: '',
  validDays: '' as NumberField,
  maxPerUser: 1 as NumberField,
  status: 'active' as CouponTemplateStatus,
}
const form = reactive({ ...defaults })

const scopeOptions = computed(() => [
  { value: 'all', label: t('admin.coupons.template.all') },
  { value: 'subscription', label: t('admin.coupons.template.subscription') },
  { value: 'balance', label: t('admin.coupons.template.balance') },
])
const statusOptions = computed(() => [
  { value: 'active', label: t('admin.coupons.template.active') },
  { value: 'disabled', label: t('admin.coupons.template.disabled') },
])
const discountOptions = computed(() => [
  { value: 'percent', label: t('admin.coupons.template.percent') },
  { value: 'fixed_amount', label: t('admin.coupons.template.fixedAmount') },
])
const validityOptions = computed(() => [
  { value: 'fixed_range', label: t('admin.coupons.template.fixedRange') },
  { value: 'relative_days', label: t('admin.coupons.template.relativeDays') },
])
const hasCurrencyConstraint = computed(() => form.discountType === 'fixed_amount' ||
  Number(form.minimum) > 0 || Number(form.maximum) > 0)
const currencyOptions = computed(() => [
  { value: 'CNY', label: 'CNY' },
  { value: 'USD', label: 'USD' },
  { value: 'ANY', label: t('admin.coupons.template.anyCurrency'), disabled: hasCurrencyConstraint.value },
])

const percentPreview = computed(() => {
  const discount = Number(form.discountValue)
  if (form.discountType !== 'percent' || !isAmount(discount) || discount <= 0 || discount >= 100) return ''
  const format = new Intl.NumberFormat(locale.value, { maximumFractionDigits: 3 })
  return t('admin.coupons.template.percentPreview', {
    discount: format.format(discount),
    factor: format.format((100 - discount) / 10),
    remaining: format.format(100 - discount),
  })
})

const shownPlans = computed(() => {
  const options = new Map(plans.value.filter(plan => plan.for_sale || form.planIds.includes(plan.id))
    .map(plan => [plan.id, plan.name]))
  const templateIds = props.template?.plan_ids ?? []
  const templateNames = props.template?.plan_names ?? []
  for (const id of form.planIds) {
    if (options.has(id)) continue
    const name = templateIds.length === templateNames.length ? templateNames[templateIds.indexOf(id)] : undefined
    options.set(id, name || t('admin.coupons.template.planId', { id }))
  }
  return Array.from(options, ([id, name]) => ({ id, name }))
})

watch([() => props.open, () => props.template], ([open, template]) => {
  if (!open) return
  saveError.value = ''
  Object.assign(form, defaults, { planIds: [] })
  if (!template) return
  Object.assign(form, {
    name: template.name,
    code: template.code,
    description: template.description,
    scope: template.scope,
    planIds: [...(template.plan_ids ?? [])],
    discountType: template.discount_type,
    discountValue: template.discount_value,
    minimum: template.min_order_amount,
    maximum: template.max_discount_amount ?? '',
    currency: template.currency,
    stackWithRechargeBonus: template.stack_with_recharge_bonus,
    stackWithInvoice: template.stack_with_invoice,
    validityType: template.validity_type,
    validFrom: localDateInput(template.valid_from),
    validUntil: localDateInput(template.valid_until),
    validDays: template.valid_days ?? '',
    maxPerUser: template.max_per_user,
    status: template.status,
  })
}, { immediate: true })

watch([hasCurrencyConstraint, () => form.currency], ([requiresCurrency, currency]) => {
  if (requiresCurrency && currency === 'ANY' && !rulesLocked.value) form.currency = null
})

watch([() => props.open, () => form.scope, rulesLocked, planReload], async ([open, scope, locked], _, onCleanup) => {
  plansLoading.value = open && scope === 'subscription' && !locked
  plans.value = []
  plansError.value = ''
  if (!plansLoading.value) return
  let stale = false
  onCleanup(() => { stale = true })
  try {
    const { data } = await adminPaymentAPI.getPlans()
    if (!stale) plans.value = data ?? []
  } catch (err: unknown) {
    if (!stale) plansError.value = requestError(err, t('admin.coupons.template.plansError'))
  } finally {
    if (!stale) plansLoading.value = false
  }
}, { immediate: true })

function localDateInput(timestamp: string | null): string {
  return timestamp ? formatDateTimeLocalInput(Date.parse(timestamp) / 1000) : ''
}

function toTimestamp(value: string, original: string | null): string | null {
  if (original && value === localDateInput(original)) return original
  const seconds = parseDateTimeLocalInput(value)
  return seconds === null ? null : new Date(seconds * 1000).toISOString()
}

function isAmount(value: number): boolean {
  return Number.isFinite(value) && value >= 0 && value < 1e18 && Number(value.toFixed(2)) === value
}

function requestError(err: unknown, fallback: string): string {
  const status = err && typeof err === 'object' && 'status' in err ? err.status : undefined
  if (status === 403) return t('admin.coupons.template.forbidden')
  switch (extractApiErrorCode(err)) {
    case 'COUPON_TEMPLATE_CODE_EXISTS':
      return t('admin.coupons.template.codeExists')
    case 'COUPON_TEMPLATE_RULES_IMMUTABLE':
      return t('admin.coupons.template.rulesChanged')
    default:
      return extractApiErrorMessage(err, fallback)
  }
}

function buildInput(): CouponTemplateInput | string {
  const name = form.name.trim()
  const code = form.code.trim()
  const maxPerUser = Number(form.maxPerUser)
  if (!name || [...name].length > 120) return t('admin.coupons.template.invalidName')
  if (!Number.isInteger(maxPerUser) || maxPerUser < 1 || maxPerUser > 100) return t('admin.coupons.template.invalidMaxPerUser')

  const editable = { name, description: form.description.trim(), status: form.status, max_per_user: maxPerUser }
  const template = props.template
  if (rulesLocked.value && template) {
    return {
      ...editable,
      code: template.code,
      scope: template.scope,
      plan_ids: template.plan_ids,
      discount_type: template.discount_type,
      discount_value: template.discount_value,
      max_discount_amount: template.max_discount_amount,
      min_order_amount: template.min_order_amount,
      currency: template.currency,
      stack_with_recharge_bonus: template.stack_with_recharge_bonus,
      stack_with_invoice: template.stack_with_invoice,
      validity_type: template.validity_type,
      valid_from: template.valid_from,
      valid_until: template.valid_until,
      valid_days: template.valid_days,
    }
  }

  if ([...code].length > 64) return t('admin.coupons.template.invalidCode')
  const percent = form.discountType === 'percent'
  const discountValue = Number(form.discountValue)
  if (!isAmount(discountValue) || discountValue <= 0 || (percent && discountValue >= 100)) {
    return t(percent ? 'admin.coupons.template.invalidPercent' : 'admin.coupons.template.invalidFixedAmount')
  }
  const minimum = Number(form.minimum)
  const maximum = form.maximum === '' ? null : Number(form.maximum)
  if (!isAmount(minimum) || (maximum !== null && !isAmount(maximum))) return t('admin.coupons.template.invalidAmountRules')
  if (!form.currency || (form.currency === 'ANY' && hasCurrencyConstraint.value)) return t('admin.coupons.template.invalidCurrency')

  const fixedRange = form.validityType === 'fixed_range'
  const validFrom = fixedRange ? toTimestamp(form.validFrom, template?.valid_from ?? null) : null
  const validUntil = fixedRange ? toTimestamp(form.validUntil, template?.valid_until ?? null) : null
  const validDays = fixedRange ? null : Number(form.validDays)
  if (fixedRange && ((form.validFrom && !validFrom) || (form.validUntil && !validUntil) ||
    (validFrom && validUntil && Date.parse(validUntil) <= Date.parse(validFrom)))) {
    return t('admin.coupons.template.invalidDateRange')
  }
  if (validDays !== null && (!Number.isInteger(validDays) || validDays < 1 || validDays > 3650)) {
    return t('admin.coupons.template.invalidDays')
  }
  return {
    ...editable,
    code,
    scope: form.scope,
    plan_ids: form.scope === 'subscription' ? form.planIds : [],
    discount_type: form.discountType,
    discount_value: discountValue,
    max_discount_amount: maximum,
    min_order_amount: minimum,
    currency: form.currency,
    stack_with_recharge_bonus: form.stackWithRechargeBonus,
    stack_with_invoice: form.stackWithInvoice,
    validity_type: form.validityType,
    valid_from: validFrom,
    valid_until: validUntil,
    valid_days: validDays,
  }
}
async function save() {
  if (saving.value) return
  saveError.value = ''
  const input = buildInput()
  if (typeof input === 'string') {
    saveError.value = input
    return
  }
  saving.value = true
  try {
    if (props.template) await adminCouponsAPI.updateTemplate(props.template.id, input)
    else await adminCouponsAPI.createTemplate(input)
    appStore.showSuccess(t('common.saved'))
    emit('close')
    emit('saved')
  } catch (err: unknown) {
    saveError.value = requestError(err, t('admin.coupons.template.saveError'))
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.section-heading {
  @apply text-sm font-semibold text-gray-900 dark:text-gray-100;
}
</style>
