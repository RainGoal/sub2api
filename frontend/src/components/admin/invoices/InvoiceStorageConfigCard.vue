<template>
  <section class="card min-w-0" aria-labelledby="invoice-storage-title" data-testid="invoice-storage-card">
    <div class="border-b border-gray-100 px-4 py-4 dark:border-dark-700 sm:px-6">
      <h3 id="invoice-storage-title" class="text-base font-semibold text-gray-900 dark:text-white">
        {{ t('admin.invoices.settings.storage.title') }}
      </h3>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.invoices.settings.storage.description') }}</p>
    </div>

    <fieldset :disabled="busy" class="min-w-0 space-y-5 p-4 sm:p-6">
      <div>
        <span id="invoice-storage-source-label" class="input-label">{{ t('admin.invoices.settings.storage.source') }}</span>
        <div class="grid grid-cols-1 gap-2 md:grid-cols-3" role="radiogroup" aria-labelledby="invoice-storage-source-label">
          <label
            v-for="source in INVOICE_STORAGE_SOURCES"
            :key="source"
            class="flex min-w-0 cursor-pointer items-start gap-3 rounded-lg border p-3 transition-colors"
            :class="draft.storage_source === source
              ? 'border-primary-400 bg-primary-50/60 dark:border-primary-700 dark:bg-primary-900/15'
              : 'border-gray-200 hover:border-gray-300 dark:border-dark-600 dark:hover:border-dark-500'"
            :data-testid="`invoice-storage-source-${source}`"
          >
            <input
              v-model="draft.storage_source"
              type="radio"
              name="invoice-storage-source"
              :value="source"
              class="mt-0.5 h-4 w-4 flex-shrink-0 border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-500 dark:bg-dark-800"
              @keydown.enter.prevent
            />
            <span class="min-w-0">
              <span class="flex flex-wrap items-center gap-1.5 text-sm font-medium text-gray-900 dark:text-white">
                {{ t(`admin.invoices.settings.storage.sources.${source}.label`) }}
                <span v-if="source === 'reuse_backup_s3'" class="badge badge-primary">{{ t('admin.invoices.settings.storage.recommended') }}</span>
              </span>
              <span class="mt-0.5 block text-xs text-gray-500 dark:text-gray-400">
                {{ t(`admin.invoices.settings.storage.sources.${source}.hint`) }}
              </span>
            </span>
          </label>
        </div>
      </div>

      <div class="grid grid-cols-1 gap-4 md:grid-cols-3">
        <div class="min-w-0">
          <label for="invoice-storage-bucket" class="input-label">
            {{ t('admin.invoices.settings.storage.bucket') }}
            <span v-if="isCustom" class="text-red-500">*</span>
          </label>
          <input
            id="invoice-storage-bucket"
            v-model="draft.storage_bucket"
            type="text"
            autocomplete="off"
            spellcheck="false"
            class="input font-mono"
            :class="{ 'input-error': errors.storage_bucket }"
            :placeholder="isCustom ? 'invoices-bucket' : t('admin.invoices.settings.storage.bucketInherit')"
            data-testid="invoice-storage-bucket"
            @keydown.enter.prevent
          />
          <p class="mt-1 text-xs" :class="errors.storage_bucket ? 'text-red-600 dark:text-red-400' : 'text-gray-500 dark:text-gray-400'">
            {{ errors.storage_bucket ? t('admin.invoices.settings.storage.bucketRequired') : isCustom ? t('admin.invoices.settings.storage.bucketCustomHint') : t('admin.invoices.settings.storage.bucketReuseHint') }}
          </p>
        </div>
        <div class="min-w-0">
          <label for="invoice-storage-prefix" class="input-label">{{ t('admin.invoices.settings.storage.prefix') }}</label>
          <input
            id="invoice-storage-prefix"
            v-model="draft.storage_prefix"
            type="text"
            autocomplete="off"
            spellcheck="false"
            class="input font-mono"
            :class="{ 'input-error': errors.storage_prefix }"
            :placeholder="DEFAULT_INVOICE_STORAGE_PREFIX"
            data-testid="invoice-storage-prefix"
            @keydown.enter.prevent
          />
          <p class="mt-1 break-all text-xs" :class="errors.storage_prefix ? 'text-red-600 dark:text-red-400' : 'text-gray-500 dark:text-gray-400'">
            {{ errors.storage_prefix ? t('admin.invoices.settings.storage.prefixInvalid') : t('admin.invoices.settings.storage.prefixHint', { path: keyPreview }) }}
          </p>
        </div>
        <div class="min-w-0">
          <label for="invoice-storage-retention" class="input-label">{{ t('admin.invoices.settings.storage.retention') }}</label>
          <div class="relative">
            <input
              id="invoice-storage-retention"
              v-model.number="draft.file_retention_days"
              type="number"
              inputmode="numeric"
              min="0"
              :max="MAX_INVOICE_RETENTION_DAYS"
              step="1"
              class="input pr-10"
              :class="{ 'input-error': errors.file_retention_days }"
              data-testid="invoice-storage-retention"
              @keydown.enter.prevent
            />
            <span class="pointer-events-none absolute inset-y-0 right-0 flex items-center pr-3 text-xs text-gray-400">
              {{ t('admin.invoices.settings.storage.days') }}
            </span>
          </div>
          <p class="mt-1 text-xs" :class="errors.file_retention_days ? 'text-red-600 dark:text-red-400' : 'text-gray-500 dark:text-gray-400'">
            {{ errors.file_retention_days ? t('admin.invoices.settings.storage.retentionInvalid', { max: MAX_INVOICE_RETENTION_DAYS }) : retentionHint }}
          </p>
        </div>
      </div>

      <p class="flex items-start gap-2 rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-800 dark:border-amber-900 dark:bg-amber-900/20 dark:text-amber-300">
        <Icon name="infoCircle" size="sm" class="mt-0.5 flex-shrink-0" />
        <span>{{ t('admin.invoices.settings.storage.lifecycleNotice') }}</span>
      </p>

      <div v-if="isCustom" class="space-y-4 rounded-lg border border-gray-200 p-4 dark:border-dark-600" data-testid="invoice-storage-custom">
        <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
          <div class="min-w-0">
            <label for="invoice-storage-endpoint" class="input-label">{{ t('admin.invoices.settings.storage.endpoint') }}</label>
            <input
              id="invoice-storage-endpoint"
              v-model="draft.storage_endpoint"
              type="url"
              autocomplete="off"
              spellcheck="false"
              class="input font-mono"
              :class="{ 'input-error': errors.storage_endpoint }"
              placeholder="https://<account_id>.r2.cloudflarestorage.com"
              data-testid="invoice-storage-endpoint"
              @keydown.enter.prevent
            />
            <p class="mt-1 text-xs" :class="errors.storage_endpoint ? 'text-red-600 dark:text-red-400' : 'text-gray-500 dark:text-gray-400'">
              {{ errors.storage_endpoint ? t('admin.invoices.settings.storage.endpointInvalid') : t('admin.invoices.settings.storage.endpointHint') }}
            </p>
          </div>
          <div class="min-w-0">
            <label for="invoice-storage-region" class="input-label">{{ t('admin.invoices.settings.storage.region') }}</label>
            <input
              id="invoice-storage-region"
              v-model="draft.region"
              type="text"
              autocomplete="off"
              spellcheck="false"
              class="input font-mono"
              placeholder="auto"
              @keydown.enter.prevent
            />
          </div>
          <div class="min-w-0">
            <label for="invoice-storage-ak" class="input-label">
              {{ t('admin.invoices.settings.storage.accessKeyId') }}
              <span v-if="!config.access_key_id_configured" class="text-red-500">*</span>
            </label>
            <input
              id="invoice-storage-ak"
              v-model="draft.access_key_id"
              type="text"
              autocomplete="off"
              spellcheck="false"
              class="input font-mono"
              :class="{ 'input-error': errors.access_key_id }"
              :placeholder="config.access_key_id_configured ? t('admin.invoices.settings.storage.credentialConfigured') : ''"
              data-testid="invoice-storage-ak"
              @keydown.enter.prevent
            />
          </div>
          <div class="min-w-0">
            <label for="invoice-storage-sk" class="input-label">
              {{ t('admin.invoices.settings.storage.secretAccessKey') }}
              <span v-if="!config.secret_access_key_configured" class="text-red-500">*</span>
            </label>
            <input
              id="invoice-storage-sk"
              v-model="draft.secret_access_key"
              type="password"
              autocomplete="new-password"
              class="input font-mono"
              :class="{ 'input-error': errors.secret_access_key }"
              :placeholder="config.secret_access_key_configured ? t('admin.invoices.settings.storage.credentialConfigured') : ''"
              data-testid="invoice-storage-sk"
              @keydown.enter.prevent
            />
          </div>
        </div>
        <p
          class="text-xs"
          :class="errors.access_key_id || errors.secret_access_key ? 'text-red-600 dark:text-red-400' : 'text-gray-500 dark:text-gray-400'"
        >
          {{ errors.access_key_id || errors.secret_access_key ? t('admin.invoices.settings.storage.credentialRequired') : t('admin.invoices.settings.storage.credentialHint') }}
        </p>
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="min-w-0">
            <label for="invoice-storage-path-style" class="text-sm font-medium text-gray-900 dark:text-white">
              {{ t('admin.invoices.settings.storage.forcePathStyle') }}
            </label>
            <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.invoices.settings.storage.forcePathStyleHint') }}</p>
          </div>
          <Toggle id="invoice-storage-path-style" v-model="draft.force_path_style" />
        </div>
      </div>
    </fieldset>

    <div class="space-y-3 border-t border-gray-100 px-4 py-4 dark:border-dark-700 sm:px-6">
      <div
        v-if="testResult"
        class="flex items-start gap-2 rounded-lg border px-3 py-2 text-sm"
        :class="testResult.ok
          ? 'border-green-200 bg-green-50 text-green-800 dark:border-green-900 dark:bg-green-900/20 dark:text-green-200'
          : 'border-red-200 bg-red-50 text-red-800 dark:border-red-900 dark:bg-red-900/20 dark:text-red-200'"
        role="status"
        data-testid="invoice-storage-test-result"
      >
        <Icon :name="testResult.ok ? 'checkCircle' : 'xCircle'" size="sm" class="mt-0.5 flex-shrink-0" />
        <span>{{ testResult.message }}</span>
      </div>
      <p v-if="submitError" role="alert" class="text-sm text-red-700 dark:text-red-300" data-testid="invoice-storage-error">
        {{ submitError }}
      </p>
      <div class="flex flex-wrap items-center justify-between gap-3">
        <p class="text-xs text-gray-500 dark:text-gray-400">
          {{ dirty ? t('admin.invoices.settings.storage.unsavedTestHint') : t('admin.invoices.settings.storage.stepUpHint') }}
        </p>
        <div class="flex flex-wrap gap-2">
          <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || !dirty" @click="reset">
            {{ t('admin.invoices.settings.discard') }}
          </button>
          <button
            type="button"
            class="btn btn-secondary btn-sm"
            :disabled="busy"
            data-testid="invoice-storage-test"
            @click="testConnection"
          >
            {{ testing ? t('admin.invoices.settings.storage.testing') : t('admin.invoices.settings.storage.test') }}
          </button>
          <button
            type="button"
            class="btn btn-primary btn-sm"
            :disabled="busy || !dirty"
            data-testid="invoice-storage-save"
            @click="save"
          >
            {{ saving ? t('common.saving') : t('admin.invoices.settings.storage.save') }}
          </button>
        </div>
      </div>
    </div>

    <!-- Outside the settings form so Enter in the code inputs cannot submit it. -->
    <Teleport to="body">
      <TotpStepUpDialog :controller="stepUp" />
    </Teleport>
  </section>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import Toggle from '@/components/common/Toggle.vue'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { invoiceErrorMessage } from './invoiceErrors'
import { useAppStore } from '@/stores'
import { isStepUpBlocked, isStepUpCancelled, stepUpBlockReason, useStepUp } from '@/composables/useStepUp'
import { adminInvoicesAPI, type InvoiceConfig } from '@/api/admin/invoices'
import {
  DEFAULT_INVOICE_STORAGE_PREFIX,
  INVOICE_STORAGE_SOURCES,
  MAX_INVOICE_RETENTION_DAYS,
  buildInvoiceStoragePayload,
  invoiceStorageDraftFromConfig,
  normalizeInvoiceStoragePrefix,
  validateInvoiceStorageDraft,
  type InvoiceStorageDraft
} from '@/utils/invoice'

const props = defineProps<{ config: InvoiceConfig }>()
const emit = defineEmits<{ (e: 'saved', config: InvoiceConfig): void }>()

const { t } = useI18n()
const appStore = useAppStore()
const stepUp = useStepUp()

const draft = reactive<InvoiceStorageDraft>(invoiceStorageDraftFromConfig(props.config))
const initialSnapshot = ref('')
const saving = ref(false)
const testing = ref(false)
const submitError = ref('')
const testResult = ref<{ ok: boolean; message: string } | null>(null)
const busy = computed(() => saving.value || testing.value)

function load(config: InvoiceConfig) {
  const next = invoiceStorageDraftFromConfig(config)
  Object.assign(draft, next)
  initialSnapshot.value = JSON.stringify(next)
}

watch(() => props.config, load, { immediate: true })

watch(draft, () => {
  submitError.value = ''
  testResult.value = null
}, { deep: true })

const isCustom = computed(() => draft.storage_source === 'custom')
const dirty = computed(() => JSON.stringify(draft) !== initialSnapshot.value)
const errors = computed(() => validateInvoiceStorageDraft(draft, {
  accessKey: !!props.config.access_key_id_configured,
  secretKey: !!props.config.secret_access_key_configured
}))
const hasErrors = computed(() => Object.keys(errors.value).length > 0)
const keyPreview = computed(() => `${normalizeInvoiceStoragePrefix(draft.storage_prefix)}YYYY/MM/INV…_xxxxxxxx.pdf`)
const retentionHint = computed(() => {
  const days = draft.file_retention_days
  return days === 0
    ? t('admin.invoices.settings.storage.retentionForever')
    : t('admin.invoices.settings.storage.retentionHint', { days: typeof days === 'number' ? days : '-' })
})

function reset() {
  load(props.config)
}

function stepUpFailure(error: unknown): string | null {
  if (isStepUpCancelled(error)) return ''
  if (isStepUpBlocked(error)) {
    return stepUpBlockReason(error) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN'
      ? t('stepUp.adminApiKeyForbidden')
      : t('stepUp.notEnabled')
  }
  return null
}

async function testConnection() {
  if (busy.value) return
  if (hasErrors.value) {
    submitError.value = t('admin.invoices.settings.fixErrors')
    return
  }
  testing.value = true
  testResult.value = null
  submitError.value = ''
  const payload = buildInvoiceStoragePayload(draft)
  try {
    await stepUp.run(() => adminInvoicesAPI.testStorage(payload))
    testResult.value = { ok: true, message: t('admin.invoices.settings.storage.testSuccess') }
  } catch (error) {
    const stepUpMessage = stepUpFailure(error)
    if (stepUpMessage === '') return
    testResult.value = {
      ok: false,
      message: stepUpMessage ?? invoiceErrorMessage(error, t, t('admin.invoices.settings.storage.testFailed'))
    }
  } finally {
    testing.value = false
  }
}

async function save() {
  if (busy.value || !dirty.value) return
  if (hasErrors.value) {
    submitError.value = t('admin.invoices.settings.fixErrors')
    return
  }
  saving.value = true
  submitError.value = ''
  const payload = buildInvoiceStoragePayload(draft)
  try {
    const saved = await stepUp.run(() => adminInvoicesAPI.updateStorageConfig(payload))
    emit('saved', saved)
    appStore.showSuccess(t('admin.invoices.settings.storage.saved'))
  } catch (error) {
    const stepUpMessage = stepUpFailure(error)
    if (stepUpMessage === '') return
    submitError.value = stepUpMessage ?? invoiceErrorMessage(error, t, t('admin.invoices.settings.saveFailed'))
  } finally {
    saving.value = false
  }
}
</script>
