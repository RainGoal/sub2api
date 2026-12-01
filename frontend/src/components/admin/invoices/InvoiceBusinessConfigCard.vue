<template>
  <section class="card min-w-0" aria-labelledby="invoice-business-title" data-testid="invoice-business-card">
    <div class="flex flex-wrap items-start justify-between gap-3 border-b border-gray-100 px-4 py-4 dark:border-dark-700 sm:px-6">
      <div class="min-w-0">
        <h3 id="invoice-business-title" class="text-base font-semibold text-gray-900 dark:text-white">
          {{ t('admin.invoices.settings.business.title') }}
        </h3>
        <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.invoices.settings.business.description') }}</p>
      </div>
      <span class="badge" :class="config.enabled ? 'badge-success' : 'badge-gray'">
        {{ config.enabled ? t('admin.invoices.settings.business.statusOn') : t('admin.invoices.settings.business.statusOff') }}
      </span>
    </div>

    <fieldset :disabled="saving" class="min-w-0 space-y-6 p-4 sm:p-6">
      <!-- Master switch -->
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="min-w-0">
          <label for="invoice-enabled" class="font-medium text-gray-900 dark:text-white">
            {{ t('admin.invoices.settings.business.enabled') }}
          </label>
          <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('admin.invoices.settings.business.enabledHint') }}</p>
        </div>
        <Toggle id="invoice-enabled" v-model="draft.enabled" data-testid="invoice-enabled" />
      </div>

      <div class="grid grid-cols-1 gap-5 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        <!-- Bonus retention -->
        <div class="min-w-0">
          <span id="invoice-bonus-label" class="input-label">{{ t('admin.invoices.settings.business.bonusKeep') }}</span>
          <div
            class="flex flex-wrap gap-1 rounded-lg border border-gray-200 bg-gray-50 p-0.5 dark:border-dark-600 dark:bg-dark-800"
            role="radiogroup"
            aria-labelledby="invoice-bonus-label"
          >
            <button
              v-for="option in bonusOptions"
              :key="option.value"
              type="button"
              role="radio"
              :aria-checked="bonusMode === option.value"
              class="min-w-0 flex-1 rounded-md px-3 py-1.5 text-sm font-medium transition-colors"
              :class="bonusMode === option.value
                ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                : 'text-gray-500 hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-200'"
              :data-testid="`invoice-bonus-${option.value}`"
              @click="setBonusMode(option.value)"
            >
              {{ option.label }}
            </button>
          </div>
          <div v-if="bonusMode === 'custom'" class="relative mt-2 max-w-48">
            <input
              id="invoice-bonus-custom"
              v-model.number="draft.bonus_keep_percent"
              type="number"
              inputmode="decimal"
              min="0"
              max="100"
              step="0.01"
              class="input pr-8"
              :class="{ 'input-error': errors.bonus_keep_percent }"
              :aria-label="t('admin.invoices.settings.business.bonusKeepCustom')"
              data-testid="invoice-bonus-custom-input"
              @keydown.enter.prevent
            />
            <span class="pointer-events-none absolute inset-y-0 right-0 flex items-center pr-3 text-xs text-gray-400">%</span>
          </div>
          <p v-if="errors.bonus_keep_percent" class="mt-1 text-xs text-red-600 dark:text-red-400">
            {{ t('admin.invoices.settings.business.bonusKeepInvalid') }}
          </p>
          <p v-else class="mt-1 text-xs text-gray-500 dark:text-gray-400" data-testid="invoice-bonus-hint">{{ bonusHint }}</p>
        </div>

        <!-- Max orders -->
        <div class="min-w-0">
          <label for="invoice-max-orders" class="input-label">{{ t('admin.invoices.settings.business.maxOrders') }}</label>
          <input
            id="invoice-max-orders"
            v-model.number="draft.max_orders_per_application"
            type="number"
            inputmode="numeric"
            :min="MIN_INVOICE_ORDERS_PER_APPLICATION"
            :max="MAX_INVOICE_ORDERS_PER_APPLICATION"
            step="1"
            class="input max-w-48"
            :class="{ 'input-error': errors.max_orders_per_application }"
            data-testid="invoice-max-orders"
            @keydown.enter.prevent
          />
          <p
            class="mt-1 text-xs"
            :class="errors.max_orders_per_application ? 'text-red-600 dark:text-red-400' : 'text-gray-500 dark:text-gray-400'"
          >
            {{ t('admin.invoices.settings.business.maxOrdersHint', { min: MIN_INVOICE_ORDERS_PER_APPLICATION, max: MAX_INVOICE_ORDERS_PER_APPLICATION }) }}
          </p>
        </div>
      </div>

      <!-- Tax tiers -->
      <div class="space-y-3">
        <div>
          <h4 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.invoices.settings.tiers.sectionTitle') }}</h4>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.invoices.settings.tiers.sectionHint') }}</p>
        </div>
        <div class="grid grid-cols-1 gap-4 xl:grid-cols-2">
          <InvoiceTaxTierEditor
            v-model="draft.normal_tax_tiers"
            v-model:enabled="draft.normal_enabled"
            invoice-type="normal"
            :list-error="errors.normal_tax_tiers"
            :disabled="saving"
          />
          <InvoiceTaxTierEditor
            v-model="draft.special_tax_tiers"
            v-model:enabled="draft.special_enabled"
            invoice-type="special"
            :list-error="errors.special_tax_tiers"
            :disabled="saving"
          />
        </div>
      </div>

      <!-- Channels -->
      <div class="space-y-3" data-testid="invoice-channels">
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div class="min-w-0">
            <h4 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.invoices.settings.channels.title') }}</h4>
            <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.invoices.settings.channels.hint') }}</p>
          </div>
          <div class="flex items-center gap-2">
            <span class="text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.invoices.settings.channels.selected', { count: draft.channel_instance_ids.length }) }}
            </span>
            <button
              type="button"
              class="btn btn-secondary btn-sm"
              :disabled="channelsLoading"
              :title="t('admin.invoices.settings.channels.refresh')"
              data-testid="invoice-channels-refresh"
              @click="emit('refreshChannels')"
            >
              <Icon name="refresh" size="sm" :class="channelsLoading ? 'animate-spin' : ''" />
              <span class="ml-1">{{ t('admin.invoices.settings.channels.refresh') }}</span>
            </button>
          </div>
        </div>

        <div
          v-if="channels.length === 0"
          class="rounded-lg border border-dashed border-gray-300 px-3 py-3 text-sm text-gray-500 dark:border-dark-600 dark:text-gray-400"
        >
          {{ t('admin.invoices.settings.channels.empty') }}
        </div>
        <div v-else class="grid grid-cols-1 gap-2 md:grid-cols-2">
          <label
            v-for="channel in channels"
            :key="channel.id"
            class="flex min-w-0 cursor-pointer items-start gap-3 rounded-lg border p-3 transition-colors"
            :class="isChannelSelected(channel.id)
              ? 'border-primary-400 bg-primary-50/60 dark:border-primary-700 dark:bg-primary-900/15'
              : 'border-gray-200 hover:border-gray-300 dark:border-dark-600 dark:hover:border-dark-500'"
            :data-testid="`invoice-channel-${channel.id}`"
          >
            <input
              type="checkbox"
              class="mt-0.5 h-4 w-4 flex-shrink-0 rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-500 dark:bg-dark-800"
              :checked="isChannelSelected(channel.id)"
              @change="toggleChannel(channel.id)"
              @keydown.enter.prevent
            />
            <span class="min-w-0 flex-1">
              <span class="flex flex-wrap items-center gap-1.5">
                <span class="truncate text-sm font-medium text-gray-900 dark:text-white">{{ channel.name || `#${channel.id}` }}</span>
                <span class="badge badge-gray">{{ providerLabel(channel.provider_key) }}</span>
                <span class="badge badge-success">{{ channel.currency }}</span>
              </span>
              <span class="mt-1.5 flex flex-wrap gap-1">
                <span
                  v-for="method in channel.supported_types"
                  :key="method"
                  class="rounded bg-gray-100 px-1.5 py-0.5 text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-300"
                >{{ paymentMethodLabel(method) }}</span>
              </span>
              <span class="mt-1 block font-mono text-xs text-gray-400 dark:text-gray-500">ID #{{ channel.id }}</span>
            </span>
          </label>
        </div>

        <div
          v-if="unavailableIds.length > 0"
          class="rounded-lg border px-3 py-2.5 text-sm"
          :class="errors.channel_instance_ids
            ? 'border-red-200 bg-red-50 text-red-700 dark:border-red-900 dark:bg-red-900/20 dark:text-red-300'
            : 'border-amber-200 bg-amber-50 text-amber-800 dark:border-amber-900 dark:bg-amber-900/20 dark:text-amber-300'"
          role="status"
          data-testid="invoice-channels-unavailable"
        >
          <p>{{ t('admin.invoices.settings.channels.unavailable') }}</p>
          <div class="mt-2 flex flex-wrap gap-1.5">
            <button
              v-for="id in unavailableIds"
              :key="id"
              type="button"
              class="inline-flex items-center gap-1 rounded-md border border-current px-2 py-0.5 font-mono text-xs"
              :title="t('admin.invoices.settings.channels.removeUnavailable')"
              @click="toggleChannel(id)"
            >
              #{{ id }}
              <Icon name="x" size="xs" />
            </button>
          </div>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-3 rounded-lg bg-gray-50 px-3 py-2.5 dark:bg-dark-800">
          <div class="min-w-0">
            <label for="invoice-exclusive" class="text-sm font-medium text-gray-900 dark:text-white">
              {{ t('admin.invoices.settings.channels.exclusive') }}
            </label>
            <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.invoices.settings.channels.exclusiveHint') }}</p>
          </div>
          <Toggle id="invoice-exclusive" v-model="draft.exclusive_channels" data-testid="invoice-exclusive" />
        </div>
      </div>

      <!-- Notice -->
      <div>
        <label for="invoice-notice" class="input-label">{{ t('admin.invoices.settings.business.notice') }}</label>
        <textarea
          id="invoice-notice"
          v-model="draft.notice_markdown"
          rows="5"
          class="input font-mono text-sm"
          :class="{ 'input-error': errors.notice_markdown }"
          :placeholder="t('admin.invoices.settings.business.noticePlaceholder')"
          data-testid="invoice-notice"
        ></textarea>
        <div class="mt-1 flex flex-wrap items-center justify-between gap-2 text-xs">
          <span class="text-gray-500 dark:text-gray-400">{{ t('admin.invoices.settings.business.noticeHint') }}</span>
          <span
            class="tabular-nums"
            :class="errors.notice_markdown ? 'font-medium text-red-600 dark:text-red-400' : 'text-gray-400 dark:text-gray-500'"
            data-testid="invoice-notice-count"
          >{{ noticeCount }} / {{ MAX_INVOICE_NOTICE_CHARS }}</span>
        </div>
      </div>
    </fieldset>

    <div class="space-y-3 border-t border-gray-100 px-4 py-4 dark:border-dark-700 sm:px-6">
      <ul v-if="warnings.length > 0" class="space-y-1" data-testid="invoice-business-warnings">
        <li
          v-for="warning in warnings"
          :key="warning"
          class="flex items-start gap-2 text-sm text-amber-700 dark:text-amber-300"
        >
          <Icon name="exclamationTriangle" size="sm" class="mt-0.5 flex-shrink-0" />
          <span>{{ t(`admin.invoices.settings.business.warnings.${warning}`) }}</span>
        </li>
      </ul>
      <p v-if="submitError" role="alert" class="text-sm text-red-700 dark:text-red-300" data-testid="invoice-business-error">
        {{ submitError }}
      </p>
      <div class="flex flex-wrap items-center justify-between gap-3">
        <p class="text-xs text-gray-500 dark:text-gray-400">
          {{ dirty ? t('admin.invoices.settings.unsaved') : t('admin.invoices.settings.independentSave') }}
        </p>
        <div class="flex flex-wrap gap-2">
          <button type="button" class="btn btn-secondary btn-sm" :disabled="saving || !dirty" @click="reset">
            {{ t('admin.invoices.settings.discard') }}
          </button>
          <button
            type="button"
            class="btn btn-primary btn-sm"
            :disabled="saving || !dirty"
            data-testid="invoice-business-save"
            @click="save"
          >
            {{ saving ? t('common.saving') : t('admin.invoices.settings.business.save') }}
          </button>
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import Toggle from '@/components/common/Toggle.vue'
import InvoiceTaxTierEditor from './InvoiceTaxTierEditor.vue'
import { invoiceErrorMessage } from './invoiceErrors'
import { invoicePaymentMethodLabel, invoiceProviderLabel } from './invoiceLabels'
import { useAppStore } from '@/stores'
import {
  adminInvoicesAPI,
  type InvoiceBusinessConfig,
  type InvoiceConfig,
  type InvoiceEligibleChannel
} from '@/api/admin/invoices'
import {
  MAX_INVOICE_NOTICE_CHARS,
  MAX_INVOICE_ORDERS_PER_APPLICATION,
  MIN_INVOICE_ORDERS_PER_APPLICATION,
  buildInvoiceBusinessPayload,
  countInvoiceChars,
  formatInvoicePercent,
  invoiceBonusKeepMode,
  invoiceBusinessDraftFromConfig,
  invoiceBusinessWarnings,
  unavailableInvoiceChannelIds,
  validateInvoiceBusinessDraft,
  type InvoiceBonusKeepMode,
  type InvoiceBusinessDraft
} from '@/utils/invoice'

const props = defineProps<{
  config: InvoiceBusinessConfig
  channels: InvoiceEligibleChannel[]
  channelsLoading?: boolean
}>()

const emit = defineEmits<{
  (e: 'saved', config: InvoiceConfig): void
  (e: 'refreshChannels'): void
}>()

const { t } = useI18n()
const appStore = useAppStore()

const draft = reactive<InvoiceBusinessDraft>(invoiceBusinessDraftFromConfig(props.config))
const initialSnapshot = ref('')
const bonusMode = ref<InvoiceBonusKeepMode>('none')
const saving = ref(false)
const submitError = ref('')

function load(config: InvoiceBusinessConfig) {
  const next = invoiceBusinessDraftFromConfig(config)
  Object.assign(draft, next)
  initialSnapshot.value = JSON.stringify(next)
  bonusMode.value = invoiceBonusKeepMode(next.bonus_keep_percent)
  submitError.value = ''
}

watch(() => props.config, load, { immediate: true })

const dirty = computed(() => JSON.stringify(draft) !== initialSnapshot.value)
const errors = computed(() => validateInvoiceBusinessDraft(draft, props.channels))
const hasErrors = computed(() => Object.keys(errors.value).length > 0)
const warnings = computed(() => invoiceBusinessWarnings(draft))
const unavailableIds = computed(() => unavailableInvoiceChannelIds(draft.channel_instance_ids, props.channels))
const noticeCount = computed(() => countInvoiceChars(draft.notice_markdown))

watch(draft, () => {
  submitError.value = ''
}, { deep: true })

const bonusOptions = computed<{ value: InvoiceBonusKeepMode; label: string }[]>(() => [
  { value: 'none', label: t('admin.invoices.settings.business.bonusNone') },
  { value: 'full', label: t('admin.invoices.settings.business.bonusFull') },
  { value: 'custom', label: t('admin.invoices.settings.business.bonusCustom') }
])

const bonusHint = computed(() => {
  const keep = draft.bonus_keep_percent
  if (bonusMode.value === 'none' || keep === 0) return t('admin.invoices.settings.business.bonusNoneHint')
  if (bonusMode.value === 'full' || keep === 100) return t('admin.invoices.settings.business.bonusFullHint')
  const percent = typeof keep === 'number' && Number.isFinite(keep) ? keep : 0
  return t('admin.invoices.settings.business.bonusCustomHint', {
    percent: formatInvoicePercent(percent),
    example: formatInvoicePercent((10 * percent) / 100)
  })
})

function setBonusMode(mode: InvoiceBonusKeepMode) {
  bonusMode.value = mode
  if (mode === 'none') draft.bonus_keep_percent = 0
  else if (mode === 'full') draft.bonus_keep_percent = 100
  else if (draft.bonus_keep_percent === 0 || draft.bonus_keep_percent === 100) draft.bonus_keep_percent = 50
}

function isChannelSelected(id: string): boolean {
  return draft.channel_instance_ids.includes(id)
}

function toggleChannel(id: string) {
  draft.channel_instance_ids = isChannelSelected(id)
    ? draft.channel_instance_ids.filter((item) => item !== id)
    : [...draft.channel_instance_ids, id]
}

const providerLabel = (key: string) => invoiceProviderLabel(t, key)
const paymentMethodLabel = (method: string) => invoicePaymentMethodLabel(t, method)

function reset() {
  load(props.config)
}

async function save() {
  if (saving.value || !dirty.value) return
  if (hasErrors.value) {
    submitError.value = t('admin.invoices.settings.fixErrors')
    return
  }
  saving.value = true
  submitError.value = ''
  try {
    const saved = await adminInvoicesAPI.updateConfig(buildInvoiceBusinessPayload(draft))
    emit('saved', saved)
    appStore.showSuccess(t('admin.invoices.settings.business.saved'))
  } catch (error) {
    submitError.value = invoiceErrorMessage(error, t, t('admin.invoices.settings.saveFailed'))
  } finally {
    saving.value = false
  }
}
</script>
