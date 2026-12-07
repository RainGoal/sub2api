<template>
  <BaseDialog :show="show" :title="text('unstableAccounts')" width="wide" @close="$emit('close')">
    <div class="space-y-4 text-sm text-gray-800 dark:text-gray-100">
      <label class="inline-block w-full space-y-1 sm:w-auto">
        <span class="block text-xs font-medium text-gray-600 dark:text-gray-400">{{ text('window') }}</span>
        <select v-model="selectedWindow" class="input" data-testid="unstable-window">
          <option v-for="value in windows" :key="value" :value="value">{{ text('windows.' + value) }}</option>
        </select>
      </label>

      <p v-if="loading" role="status" class="text-gray-600 dark:text-gray-400">{{ t('common.loading') }}</p>
      <div v-else-if="error" role="alert" class="space-y-2 rounded-md bg-red-50 p-4 text-red-800 dark:bg-red-950/40 dark:text-red-200">
        <p>{{ text(error === 'forbidden' ? 'noPermission' : 'unstableLoadError') }}</p>
        <button v-if="error === 'failed'" type="button" class="btn btn-secondary btn-sm" @click="reload">
          {{ text('retry') }}
        </button>
      </div>
      <MonitorAccountAttributionList
        v-else-if="data?.items?.length"
        :accounts="data.items"
        unstable
        @diagnose="$emit('diagnose', $event)"
      />
      <p v-else class="text-gray-600 dark:text-gray-400">{{ text('emptyUnstable') }}</p>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { MonitorUnstableAccountsParams, MonitorUnstableAccountsResponse } from '@/api/admin/channelMonitorDiagnostics'
import BaseDialog from '@/components/common/BaseDialog.vue'
import MonitorAccountAttributionList from './MonitorAccountAttributionList.vue'
import { useMonitorDiagnosticLabels, useMonitorDiagnosticRequest } from './useMonitorDiagnostics'

const props = defineProps<{ show: boolean }>()
defineEmits<{
  (e: 'close'): void
  (e: 'diagnose', monitor: { id: number; name: string }): void
}>()

const { t } = useI18n()
const { text } = useMonitorDiagnosticLabels()
const windows = ['1h', '6h', '24h'] as const
const selectedWindow = ref<NonNullable<MonitorUnstableAccountsParams['window']>>('24h')
const { data, loading, error, clear, load } = useMonitorDiagnosticRequest<MonitorUnstableAccountsResponse>()

function reload() {
  void load(signal => adminAPI.channelMonitor.listUnstableAccounts({ window: selectedWindow.value }, { signal }))
}

watch([() => props.show, selectedWindow], ([show]) => {
  if (show) reload()
  else clear()
}, { immediate: true })
</script>
