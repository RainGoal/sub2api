<template>
  <BaseDialog
    :show="show"
    :title="t('admin.channelMonitor.runResultTitle')"
    :width="results.some(result => result.diagnostic) ? 'wide' : 'normal'"
    @close="$emit('close')"
  >
    <div class="space-y-2">
      <div
        v-for="r in results"
        :key="r.model"
        class="space-y-3 rounded-lg border border-gray-200 px-3 py-2 text-sm dark:border-dark-600"
      >
        <div class="flex flex-wrap items-start justify-between gap-x-3 gap-y-1">
          <div class="flex min-w-0 flex-col">
            <span class="break-words font-medium text-gray-900 dark:text-white">{{ formatMonitorModel(r.model) }}</span>
            <span v-if="r.message" class="break-words text-xs text-gray-500 dark:text-gray-400">{{ r.message }}</span>
            <MonitorQuotaView :snapshot="r.quota" class="mt-1" />
          </div>
          <div class="flex flex-none items-center gap-2">
            <span
              class="inline-flex items-center rounded-full px-2 py-0.5 text-[11px]"
              :class="statusBadgeClass(r.diagnostic && r.status === 'error' ? 'failed' : r.status)"
            >
              {{ statusLabel(r.status) }}
            </span>
            <span class="text-xs text-gray-500 dark:text-gray-400">{{ formatLatency(r.latency_ms) }} ms</span>
          </div>
        </div>
        <MonitorDiagnosticDetail
          v-if="r.diagnostic"
          :diagnostic="r.diagnostic"
          class="border-t border-gray-200 pt-3 dark:border-dark-600"
        />
      </div>
    </div>
    <template #footer>
      <div class="flex justify-end">
        <button @click="$emit('close')" class="btn btn-primary">
          {{ t('common.close') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { CheckResult } from '@/api/admin/channelMonitor'
import BaseDialog from '@/components/common/BaseDialog.vue'
import MonitorQuotaView from '@/components/common/MonitorQuotaView.vue'
import { useChannelMonitorFormat } from '@/composables/useChannelMonitorFormat'
import MonitorDiagnosticDetail from './MonitorDiagnosticDetail.vue'

defineProps<{
  show: boolean
  results: CheckResult[]
}>()

defineEmits<{
  (e: 'close'): void
}>()

const { t } = useI18n()
const { statusLabel, statusBadgeClass, formatLatency, formatMonitorModel } = useChannelMonitorFormat()
</script>
