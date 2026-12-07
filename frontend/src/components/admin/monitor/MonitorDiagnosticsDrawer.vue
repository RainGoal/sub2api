<template>
  <BaseDialog
    :show="Boolean(monitor)"
    :title="text('title', { name: monitor?.name ?? '' })"
    placement="right"
    width="extra-wide"
    @close="$emit('close')"
  >
    <div class="space-y-6 text-sm text-gray-800 dark:text-gray-100">
      <div class="flex flex-wrap gap-3">
        <label class="min-w-0 flex-1 basis-36 space-y-1 sm:flex-none">
          <span class="block text-xs font-medium text-gray-600 dark:text-gray-400">{{ text('window') }}</span>
          <select v-model="selectedWindow" class="input min-w-0" data-testid="diagnostic-window">
            <option v-for="value in windows" :key="value" :value="value">{{ text('windows.' + value) }}</option>
          </select>
        </label>
        <label v-if="models.length > 1" class="min-w-0 flex-1 basis-36 space-y-1 sm:max-w-xs">
          <span class="block text-xs font-medium text-gray-600 dark:text-gray-400">{{ text('model') }}</span>
          <select v-model="model" class="input min-w-0" data-testid="diagnostic-model">
            <option v-for="value in models" :key="value" :value="value === primaryModel ? '' : value">
              {{ formatMonitorModel(value) }}
            </option>
          </select>
        </label>
        <label class="min-w-0 flex-1 basis-36 space-y-1 sm:flex-none">
          <span class="block text-xs font-medium text-gray-600 dark:text-gray-400">{{ text('status') }}</span>
          <select v-model="status" class="input min-w-0" data-testid="diagnostic-status">
            <option v-for="value in statuses" :key="value" :value="value">{{ text('statuses.' + value) }}</option>
          </select>
        </label>
      </div>

      <p v-if="loading" role="status" class="text-gray-600 dark:text-gray-400">{{ t('common.loading') }}</p>
      <div v-else-if="error" role="alert" class="space-y-2 rounded-md bg-red-50 p-4 text-red-800 dark:bg-red-950/40 dark:text-red-200">
        <p>{{ text(error === 'forbidden' ? 'noPermission' : 'loadError') }}</p>
        <button v-if="error === 'failed'" type="button" class="btn btn-secondary btn-sm" @click="reload">
          {{ text('retry') }}
        </button>
      </div>

      <template v-else-if="data">
        <section class="rounded-lg border border-gray-200 bg-gray-50 p-3 dark:border-dark-700 dark:bg-dark-900/40 sm:p-4">
          <div class="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
            <div>
              <h4 class="font-semibold">{{ text('coverage') }}</h4>
              <p class="mt-0.5 break-words text-xs text-gray-600 dark:text-gray-400">
                {{ formatMonitorModel(model || data.monitor.primary_model) }}
                <span v-if="data.coverage.group_name"> · {{ text('group', { name: data.coverage.group_name }) }}</span>
              </p>
            </div>
            <p
              v-if="data.coverage.single_point_risk"
              class="inline-flex items-center gap-1 rounded-md bg-amber-100 px-2 py-1 text-xs font-semibold text-amber-900 dark:bg-amber-500/15 dark:text-amber-200"
            >
              <Icon name="exclamationTriangle" size="sm" />
              {{ text('singlePoint') }}
            </p>
          </div>

          <template v-if="data.coverage.bound_group_id">
            <p class="mt-2 font-medium tabular-nums">
              {{ text('coverageCount', {
                supported: data.coverage.model_supported_accounts,
                schedulable: data.coverage.schedulable_accounts,
                total: data.coverage.total_accounts,
              }) }}
            </p>
            <div class="mt-3 grid gap-3 text-xs sm:grid-cols-2">
              <MonitorDiagnosticAccountList :title="text('covered')" :accounts="data.coverage.covered_accounts ?? []" />
              <MonitorDiagnosticAccountList :title="text('excluded')" :accounts="data.coverage.excluded_accounts ?? []" />
            </div>
          </template>
          <p v-else class="mt-2 text-xs text-gray-600 dark:text-gray-400">{{ text('noGroup') }}</p>
        </section>

        <section class="space-y-3">
          <h4 class="text-base font-semibold">{{ text('attribution') }}</h4>
          <MonitorAccountAttributionList v-if="data.account_attribution?.length" :accounts="data.account_attribution" />
          <p v-else class="text-gray-600 dark:text-gray-400">{{ text('emptyAttribution') }}</p>
        </section>

        <section class="space-y-3">
          <h4 class="text-base font-semibold">{{ text('timeline') }}</h4>
          <dl class="grid grid-cols-2 divide-y divide-gray-200 rounded-lg border border-gray-200 text-xs dark:divide-dark-700 dark:border-dark-700 sm:grid-cols-4 sm:divide-x sm:divide-y-0">
            <div v-for="metric in summaryMetrics" :key="metric.key" class="px-3 py-2">
              <dt class="text-gray-600 dark:text-gray-400">{{ text(metric.key) }}</dt>
              <dd class="mt-1 text-base font-semibold tabular-nums" :class="metric.color">{{ metric.count }}</dd>
            </div>
          </dl>
          <dl v-if="causeCounts.length" class="flex flex-wrap gap-x-3 gap-y-1 text-xs text-gray-600 dark:text-gray-400">
            <dt class="font-medium">{{ text('causes') }}</dt>
            <dd v-for="[cause, count] in causeCounts" :key="cause">{{ causeLabel(cause) }} ×{{ count }}</dd>
          </dl>
          <p v-if="!data.items?.length" class="text-gray-600 dark:text-gray-400">{{ text('emptyTimeline') }}</p>
          <ol v-else class="divide-y divide-gray-200 rounded-lg border border-gray-200 dark:divide-dark-700 dark:border-dark-700">
            <li v-for="item in data.items" :key="item.id">
              <details class="group">
                <summary
                  class="flex cursor-pointer list-none flex-wrap items-center gap-x-3 gap-y-1 p-3 text-sm hover:bg-gray-50 dark:hover:bg-dark-700/50 [&::-webkit-details-marker]:hidden"
                >
                  <Icon name="chevronRight" size="sm" class="flex-none text-gray-400 group-open:rotate-90" />
                  <time :datetime="item.checked_at" class="text-xs tabular-nums text-gray-600 dark:text-gray-400">
                    {{ formatDateTime(item.checked_at) }}
                  </time>
                  <span class="rounded-full px-2 py-0.5 text-xs font-medium" :class="diagnosticStatusBadge(item.status)">
                    {{ statusLabel(item.status) }}
                  </span>
                  <span class="text-xs tabular-nums text-gray-600 dark:text-gray-400">
                    {{ item.latency_ms == null ? t('monitorCommon.latencyEmpty') : text('elapsed', { ms: item.latency_ms }) }}
                  </span>
                  <span class="min-w-0 flex-1 basis-full break-words font-medium sm:basis-auto sm:text-right">
                    {{ diagnosticLabel(item.diagnostic) }}
                  </span>
                </summary>
                <div class="space-y-2 border-t border-gray-200 bg-gray-50 p-3 dark:border-dark-700 dark:bg-dark-900/40 sm:p-4">
                  <MonitorDiagnosticDetail :diagnostic="item.diagnostic" />
                  <p v-if="item.message" class="break-words text-xs text-gray-600 dark:text-gray-400">{{ item.message }}</p>
                </div>
              </details>
            </li>
          </ol>
        </section>
      </template>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { MonitorStatus } from '@/api/admin/channelMonitor'
import type {
  MonitorDiagnosticsResponse,
  MonitorDiagnosticStatus,
  MonitorDiagnosticWindow,
} from '@/api/admin/channelMonitorDiagnostics'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useChannelMonitorFormat } from '@/composables/useChannelMonitorFormat'
import { formatDateTime } from '@/utils/format'
import MonitorAccountAttributionList from './MonitorAccountAttributionList.vue'
import MonitorDiagnosticAccountList from './MonitorDiagnosticAccountList.vue'
import MonitorDiagnosticDetail from './MonitorDiagnosticDetail.vue'
import { useMonitorDiagnosticLabels, useMonitorDiagnosticRequest } from './useMonitorDiagnostics'

const props = defineProps<{
  monitor: { id: number; name: string; primary_model?: string; extra_models?: string[] } | null
}>()
defineEmits<{ (e: 'close'): void }>()

const { t } = useI18n()
const { text, causeLabel, diagnosticLabel } = useMonitorDiagnosticLabels()
const { statusLabel, statusBadgeClass, formatMonitorModel } = useChannelMonitorFormat()
const windows: MonitorDiagnosticWindow[] = ['1h', '6h', '24h', '7d']
const statuses: MonitorDiagnosticStatus[] = ['all', 'abnormal', 'error', 'degraded']
const selectedWindow = ref<MonitorDiagnosticWindow>('24h')
const status = ref<MonitorDiagnosticStatus>('all')
const model = ref('')
const { data, loading, error, clear, load } = useMonitorDiagnosticRequest<MonitorDiagnosticsResponse>()

const primaryModel = computed(() => data.value?.monitor.primary_model ?? props.monitor?.primary_model ?? '')
const extraModels = computed(() => data.value?.monitor.extra_models ?? props.monitor?.extra_models ?? [])
const models = computed(() => [...new Set([primaryModel.value, ...extraModels.value])].filter(Boolean))

const summaryMetrics = computed(() => {
  const summary = data.value?.summary
  if (!summary) return []
  return [
    { key: 'total', count: summary.total_checks, color: '' },
    { key: 'operational', count: summary.operational_count, color: 'text-emerald-700 dark:text-emerald-300' },
    { key: 'degraded', count: summary.degraded_count, color: 'text-amber-800 dark:text-amber-300' },
    { key: 'error', count: summary.error_count, color: 'text-red-700 dark:text-red-300' },
  ]
})
const causeCounts = computed(() =>
  Object.entries(data.value?.summary.cause_code_counts ?? {}).sort((a, b) => b[1] - a[1]),
)

function diagnosticStatusBadge(status: MonitorStatus) {
  return statusBadgeClass(status === 'error' ? 'failed' : status)
}

function reload() {
  if (!props.monitor) return
  const id = props.monitor.id
  void load(signal => adminAPI.channelMonitor.getDiagnostics(id, {
    window: selectedWindow.value,
    status: status.value,
    model: model.value || undefined,
  }, { signal }))
}

watch(() => props.monitor?.id, () => {
  clear()
  selectedWindow.value = '24h'
  status.value = 'all'
  model.value = ''
}, { flush: 'sync' })

watch([() => props.monitor?.id, selectedWindow, status, model], reload, { immediate: true })
</script>
