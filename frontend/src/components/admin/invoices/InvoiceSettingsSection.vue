<template>
  <div class="space-y-4" data-testid="invoice-settings-section">
    <div class="flex flex-wrap items-end justify-between gap-3 px-1">
      <div class="min-w-0">
        <h2 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('admin.invoices.settings.title') }}</h2>
        <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.invoices.settings.description') }}</p>
      </div>
      <router-link
        to="/admin/orders/invoices"
        class="inline-flex items-center gap-1 text-sm font-medium text-primary-600 hover:text-primary-700 dark:text-primary-400 dark:hover:text-primary-300"
      >
        {{ t('admin.invoices.settings.openManagement') }}
        <Icon name="arrowRight" size="sm" />
      </router-link>
    </div>

    <div v-if="loading && !loaded" class="card p-6" role="status" data-testid="invoice-settings-loading">
      <div class="space-y-3">
        <div class="h-4 w-1/3 animate-pulse rounded bg-gray-200 dark:bg-dark-700"></div>
        <div class="h-4 w-2/3 animate-pulse rounded bg-gray-200 dark:bg-dark-700"></div>
        <div class="h-24 animate-pulse rounded bg-gray-100 dark:bg-dark-800"></div>
      </div>
      <span class="sr-only">{{ t('common.loading') }}</span>
    </div>

    <div
      v-else-if="!businessConfig || !storageConfig"
      class="card flex flex-wrap items-center justify-between gap-3 p-4 sm:p-6"
      data-testid="invoice-settings-error"
    >
      <p
        role="alert"
        class="flex items-start gap-2 text-sm"
        :class="forbidden ? 'text-amber-700 dark:text-amber-300' : 'text-red-700 dark:text-red-300'"
      >
        <Icon :name="forbidden ? 'lock' : 'exclamationCircle'" size="sm" class="mt-0.5 flex-shrink-0" />
        <span>{{ loadError || t('admin.invoices.settings.loadFailed') }}</span>
      </p>
      <button v-if="!forbidden" type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="load">
        {{ t('common.tryAgain') }}
      </button>
    </div>

    <template v-else>
      <InvoiceBusinessConfigCard
        :config="businessConfig"
        :channels="channels"
        :channels-loading="channelsLoading"
        @saved="businessConfig = $event"
        @refresh-channels="refreshChannels"
      />
      <InvoiceStorageConfigCard :config="storageConfig" @saved="storageConfig = $event" />
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import InvoiceBusinessConfigCard from './InvoiceBusinessConfigCard.vue'
import InvoiceStorageConfigCard from './InvoiceStorageConfigCard.vue'
import { invoiceErrorMessage, isInvoiceForbiddenError } from './invoiceErrors'
import { useAppStore } from '@/stores'
import { adminInvoicesAPI, type InvoiceConfig, type InvoiceEligibleChannel } from '@/api/admin/invoices'

const props = defineProps<{ active: boolean }>()

const { t } = useI18n()
const appStore = useAppStore()

// Business rules and storage save through separate endpoints. Each card gets
// its own config object, so saving one section never resets edits in the other.
const businessConfig = ref<InvoiceConfig | null>(null)
const storageConfig = ref<InvoiceConfig | null>(null)
const channels = ref<InvoiceEligibleChannel[]>([])
const loading = ref(false)
const channelsLoading = ref(false)
const loadError = ref('')
const forbidden = ref(false)
const loaded = computed(() => !!businessConfig.value && !!storageConfig.value)

async function load() {
  if (loading.value) return
  loading.value = true
  loadError.value = ''
  forbidden.value = false
  try {
    const { eligible_channels: eligible, ...config } = await adminInvoicesAPI.getConfig()
    channels.value = eligible ?? []
    businessConfig.value = config
    storageConfig.value = { ...config }
  } catch (error) {
    forbidden.value = isInvoiceForbiddenError(error)
    loadError.value = invoiceErrorMessage(error, t, t('admin.invoices.settings.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function refreshChannels() {
  if (channelsLoading.value) return
  channelsLoading.value = true
  try {
    const { eligible_channels: eligible } = await adminInvoicesAPI.getConfig()
    channels.value = eligible ?? []
  } catch (error) {
    appStore.showError(invoiceErrorMessage(error, t, t('admin.invoices.settings.loadFailed')))
  } finally {
    channelsLoading.value = false
  }
}

watch(() => props.active, (active) => {
  if (active && !loaded.value) void load()
}, { immediate: true })
</script>
