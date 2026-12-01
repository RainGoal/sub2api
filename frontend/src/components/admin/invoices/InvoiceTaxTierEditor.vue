<template>
  <section
    class="min-w-0 rounded-xl border border-gray-200 dark:border-dark-600"
    :data-testid="`invoice-tier-editor-${invoiceType}`"
    :aria-labelledby="headingId"
  >
    <div class="flex flex-wrap items-start justify-between gap-3 border-b border-gray-100 px-4 py-3 dark:border-dark-700">
      <div class="min-w-0">
        <h4 :id="headingId" class="text-sm font-semibold text-gray-900 dark:text-white">
          {{ t(`admin.invoices.settings.tiers.${invoiceType}.title`) }}
        </h4>
        <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
          {{ t(`admin.invoices.settings.tiers.${invoiceType}.hint`) }}
        </p>
      </div>
      <label class="flex items-center gap-2 text-xs font-medium text-gray-600 dark:text-gray-300">
        <span>{{ enabled ? t('admin.invoices.settings.tiers.enabled') : t('admin.invoices.settings.tiers.disabled') }}</span>
        <Toggle
          :model-value="enabled"
          :disabled="disabled"
          :aria-label="t(`admin.invoices.settings.tiers.${invoiceType}.toggle`)"
          :data-testid="`invoice-tier-toggle-${invoiceType}`"
          @update:model-value="emit('update:enabled', $event)"
        />
      </label>
    </div>

    <div class="space-y-3 p-4">
      <div
        v-if="modelValue.length === 0"
        class="rounded-lg border border-dashed px-3 py-3 text-sm"
        :class="listError === 'required'
          ? 'border-red-300 text-red-600 dark:border-red-800 dark:text-red-400'
          : 'border-gray-300 text-gray-500 dark:border-dark-600 dark:text-gray-400'"
      >
        {{ listError === 'required' ? t('admin.invoices.settings.tiers.required') : t('admin.invoices.settings.tiers.empty') }}
      </div>

      <div v-else class="overflow-hidden rounded-lg border border-gray-200 dark:border-dark-600">
        <div
          class="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_2rem] items-center gap-2 bg-gray-50 px-3 py-2 text-xs font-medium text-gray-500 dark:bg-dark-800 dark:text-gray-400 sm:gap-3"
          aria-hidden="true"
        >
          <span>{{ t('admin.invoices.settings.tiers.minAmount') }}</span>
          <span>{{ t('admin.invoices.settings.tiers.taxRate') }}</span>
          <span></span>
        </div>
        <ul class="divide-y divide-gray-100 dark:divide-dark-700">
          <li
            v-for="(row, index) in modelValue"
            :key="index"
            class="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_2rem] items-center gap-2 px-3 py-2 sm:gap-3"
            data-testid="invoice-tier-row"
          >
            <div class="relative min-w-0">
              <span class="pointer-events-none absolute inset-y-0 left-0 flex items-center pl-3 text-xs text-gray-400">≥ ¥</span>
              <input
                :value="row.min_amount ?? ''"
                type="number"
                inputmode="decimal"
                step="0.01"
                min="0"
                class="input py-2 pl-10"
                :class="{ 'input-error': rowErrors[index] === 'invalidMinAmount' || rowErrors[index] === 'duplicateMinAmount' }"
                :disabled="disabled"
                :aria-label="t('admin.invoices.settings.tiers.minAmountAria', { index: index + 1 })"
                placeholder="0"
                data-testid="invoice-tier-min"
                @input="updateRow(index, 'min_amount', $event)"
                @keydown.enter.prevent
              />
            </div>
            <div class="relative min-w-0">
              <input
                :value="row.tax_rate_percent ?? ''"
                type="number"
                inputmode="decimal"
                step="0.01"
                min="0"
                :max="MAX_INVOICE_TAX_RATE"
                class="input py-2 pr-8"
                :class="{ 'input-error': rowErrors[index] === 'invalidTaxRate' }"
                :disabled="disabled"
                :aria-label="t('admin.invoices.settings.tiers.taxRateAria', { index: index + 1 })"
                placeholder="6"
                data-testid="invoice-tier-rate"
                @input="updateRow(index, 'tax_rate_percent', $event)"
                @keydown.enter.prevent
              />
              <span class="pointer-events-none absolute inset-y-0 right-0 flex items-center pr-3 text-xs text-gray-400">%</span>
            </div>
            <button
              type="button"
              class="flex h-8 w-8 items-center justify-center rounded-lg text-gray-400 hover:bg-red-50 hover:text-red-600 disabled:opacity-50 dark:hover:bg-dark-700 dark:hover:text-red-400"
              :disabled="disabled"
              :title="t('admin.invoices.settings.tiers.remove')"
              :aria-label="t('admin.invoices.settings.tiers.remove')"
              data-testid="invoice-tier-remove"
              @click="removeRow(index)"
            >
              <Icon name="x" size="sm" />
            </button>
            <p
              v-if="rowErrors[index]"
              class="col-span-3 -mt-1 text-xs"
              :class="rowErrors[index] === 'incomplete' ? 'text-gray-500 dark:text-gray-400' : 'text-red-600 dark:text-red-400'"
              data-testid="invoice-tier-row-error"
            >
              {{ t(`admin.invoices.settings.tiers.errors.${rowErrors[index]}`) }}
            </p>
            <p v-else-if="isThresholdRow(row)" class="col-span-3 -mt-1">
              <span class="badge badge-primary">{{ t('admin.invoices.settings.tiers.thresholdBadge') }}</span>
            </p>
          </li>
        </ul>
      </div>

      <div class="flex flex-wrap items-center justify-between gap-2">
        <button
          type="button"
          class="btn btn-secondary btn-sm"
          :disabled="disabled || modelValue.length >= MAX_INVOICE_TAX_TIERS"
          :data-testid="`invoice-tier-add-${invoiceType}`"
          @click="addRow"
        >
          <Icon name="plus" size="sm" class="mr-1" />
          {{ t('admin.invoices.settings.tiers.add') }}
        </button>
        <span class="text-xs text-gray-400 dark:text-gray-500">
          {{ t('admin.invoices.settings.tiers.count', { count: modelValue.length, max: MAX_INVOICE_TAX_TIERS }) }}
        </span>
      </div>
      <p v-if="listError === 'tooMany'" class="text-xs text-red-600 dark:text-red-400">
        {{ t('admin.invoices.settings.tiers.tooMany', { max: MAX_INVOICE_TAX_TIERS }) }}
      </p>

      <div
        v-if="intervals.length > 0"
        class="space-y-2 rounded-lg bg-gray-50 px-3 py-2.5 dark:bg-dark-800"
        :data-testid="`invoice-tier-preview-${invoiceType}`"
      >
        <p class="text-xs font-medium text-gray-700 dark:text-gray-300">
          {{ t('admin.invoices.settings.tiers.previewTitle') }}
        </p>
        <ul class="flex flex-wrap gap-1.5">
          <li
            v-for="(interval, index) in intervals"
            :key="index"
            class="rounded-md border px-2 py-0.5 text-xs tabular-nums"
            :class="interval.rate === null
              ? 'border-dashed border-gray-300 text-gray-400 dark:border-dark-500 dark:text-gray-500'
              : interval.threshold
                ? 'border-primary-300 bg-primary-50 text-primary-700 dark:border-primary-800 dark:bg-primary-900/20 dark:text-primary-300'
                : 'border-gray-200 bg-white text-gray-700 dark:border-dark-600 dark:bg-dark-700 dark:text-gray-200'"
            data-testid="invoice-tier-interval"
          >
            {{ intervalLabel(interval) }}
          </li>
        </ul>
        <p class="text-xs text-gray-500 dark:text-gray-400" data-testid="invoice-tier-threshold">
          {{ thresholdText }}
        </p>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import Toggle from '@/components/common/Toggle.vue'
import type { InvoiceType } from '@/api/admin/invoices'
import {
  MAX_INVOICE_TAX_RATE,
  MAX_INVOICE_TAX_TIERS,
  describeInvoiceTaxIntervals,
  formatInvoicePercent,
  formatInvoiceTierAmount,
  invoiceTierRowErrors,
  invoiceTierThreshold,
  sanitizeInvoiceTaxTiers,
  type InvoiceTaxInterval,
  type InvoiceTaxTierDraft,
  type InvoiceTierListError
} from '@/utils/invoice'

const props = defineProps<{
  modelValue: InvoiceTaxTierDraft[]
  enabled: boolean
  invoiceType: InvoiceType
  listError?: InvoiceTierListError
  disabled?: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', value: InvoiceTaxTierDraft[]): void
  (e: 'update:enabled', value: boolean): void
}>()

const { t } = useI18n()
const headingId = `invoice-tier-heading-${props.invoiceType}`

const rowErrors = computed(() => invoiceTierRowErrors(props.modelValue))
const intervals = computed(() => describeInvoiceTaxIntervals(sanitizeInvoiceTaxTiers(props.modelValue)))
const threshold = computed(() => invoiceTierThreshold(props.modelValue))

const thresholdText = computed(() => {
  if (threshold.value === null) return ''
  const type = t(`admin.invoices.type.${props.invoiceType}`)
  return threshold.value > 0
    ? t('admin.invoices.settings.tiers.thresholdHint', { amount: formatInvoiceTierAmount(threshold.value), type })
    : t('admin.invoices.settings.tiers.thresholdAny', { type })
})

function cloneRows(): InvoiceTaxTierDraft[] {
  return props.modelValue.map((row) => ({ min_amount: row.min_amount, tax_rate_percent: row.tax_rate_percent }))
}

function parseNumber(event: Event): number | null {
  const raw = (event.target as HTMLInputElement).value
  if (raw.trim() === '') return null
  const parsed = Number(raw)
  return Number.isFinite(parsed) ? parsed : null
}

// Emit only real changes so partially typed values such as "1." are not re-rendered away.
function updateRow(index: number, field: keyof InvoiceTaxTierDraft, event: Event) {
  const value = parseNumber(event)
  if (props.modelValue[index]?.[field] === value) return
  const next = cloneRows()
  next[index]![field] = value
  emit('update:modelValue', next)
}

function addRow() {
  if (props.modelValue.length >= MAX_INVOICE_TAX_TIERS) return
  emit('update:modelValue', [...cloneRows(), { min_amount: null, tax_rate_percent: null }])
}

function removeRow(index: number) {
  const next = cloneRows()
  next.splice(index, 1)
  emit('update:modelValue', next)
}

function isThresholdRow(row: InvoiceTaxTierDraft): boolean {
  return threshold.value !== null && row.min_amount === threshold.value
}

function intervalLabel(interval: InvoiceTaxInterval): string {
  const from = formatInvoiceTierAmount(interval.from)
  if (interval.rate === null) {
    return t('admin.invoices.settings.tiers.previewBelow', { from, to: formatInvoiceTierAmount(interval.to ?? 0) })
  }
  const rate = formatInvoicePercent(interval.rate)
  if (interval.to === null) return t('admin.invoices.settings.tiers.previewOpen', { from, rate })
  if (interval.to === interval.from) return t('admin.invoices.settings.tiers.previewSingle', { from, rate })
  return t('admin.invoices.settings.tiers.previewRange', { from, to: formatInvoiceTierAmount(interval.to), rate })
}
</script>
