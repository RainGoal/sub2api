<template>
  <ol class="divide-y divide-gray-200 rounded-lg border border-gray-200 dark:divide-dark-700 dark:border-dark-700">
    <li
      v-for="account in accounts"
      :key="account.account_id"
      class="grid min-w-0 gap-3 px-3 py-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,2fr)] sm:px-4"
    >
      <div class="min-w-0">
        <RouterLink
          :to="accountSearchLink(account)"
          class="break-words text-sm font-semibold text-primary-700 hover:underline dark:text-primary-300"
        >
          {{ accountLabel(account) }}
        </RouterLink>
        <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
          #{{ account.account_id }} · {{ text('priority', { priority: account.priority }) }}
        </p>
        <p v-if="account.last_issue_at" class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ text('lastIssue') }}
          <time :datetime="account.last_issue_at" class="tabular-nums">{{ formatDateTime(account.last_issue_at) }}</time>
        </p>
      </div>

      <dl class="grid min-w-0 grid-cols-2 gap-x-3 gap-y-2 text-xs lg:grid-cols-4">
        <div>
          <dt class="text-gray-600 dark:text-gray-400">{{ text('degradedImpact') }}</dt>
          <dd class="mt-0.5 font-semibold tabular-nums text-amber-800 dark:text-amber-300">
            {{ account.degraded_impact_count }}
            <span v-if="!unstable" class="font-normal">· {{ formatPercent(account.degraded_impact_rate * 100) }}</span>
          </dd>
        </div>
        <div>
          <dt class="text-gray-600 dark:text-gray-400">{{ text('errorImpact') }}</dt>
          <dd class="mt-0.5 font-semibold tabular-nums text-red-700 dark:text-red-300">
            {{ account.error_impact_count }}
            <span v-if="!unstable" class="font-normal">· {{ formatPercent(account.error_impact_rate * 100) }}</span>
          </dd>
        </div>
        <div :class="{ 'lg:col-span-2': unstable }">
          <dt class="text-gray-600 dark:text-gray-400">{{ text('failures') }}</dt>
          <dd class="mt-0.5 space-y-0.5 tabular-nums text-gray-900 dark:text-gray-100">
            <p v-if="account.probe_timeout_count">
              {{ text('timeoutCount', { count: account.probe_timeout_count }) }}
            </p>
            <p v-if="account.upstream_error_count">
              {{ text('upstreamErrorCount', { count: account.upstream_error_count }) }}
            </p>
            <p v-for="(count, code) in account.status_code_counts ?? {}" :key="code">
              {{ text('statusCodeCount', { code, count }) }}
            </p>
            <p v-if="!account.probe_timeout_count && !account.upstream_error_count && !Object.keys(account.status_code_counts ?? {}).length">
              {{ t('monitorCommon.latencyEmpty') }}
            </p>
          </dd>
        </div>
        <div v-if="!unstable">
          <dt class="text-gray-600 dark:text-gray-400">{{ text('fallbackSuccess') }}</dt>
          <dd class="mt-0.5 font-semibold tabular-nums text-emerald-700 dark:text-emerald-300">
            {{ account.final_success_count }}
          </dd>
          <dd v-if="account.final_success_avg_ms != null" class="text-gray-600 dark:text-gray-400">
            {{ text('averageLatency', { ms: Math.round(account.final_success_avg_ms) }) }}
          </dd>
        </div>
      </dl>

      <div v-if="account.affected_monitors?.length" class="sm:col-span-2">
        <p class="mb-1 text-xs text-gray-600 dark:text-gray-400">{{ text('affectedMonitors') }}</p>
        <ul class="flex flex-wrap gap-1.5">
          <li v-for="monitor in account.affected_monitors" :key="monitor.id" class="min-w-0">
            <button
              type="button"
              class="rounded-md bg-gray-100 px-2 py-1 text-left text-xs font-medium text-gray-700 hover:bg-gray-200 dark:bg-dark-700 dark:text-gray-200 dark:hover:bg-dark-600"
              @click="$emit('diagnose', monitor)"
            >
              <span class="break-words">{{ monitor.name }}</span>
            </button>
          </li>
        </ul>
      </div>
    </li>
  </ol>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { MonitorAccountAttribution } from '@/api/admin/channelMonitorDiagnostics'
import { useChannelMonitorFormat } from '@/composables/useChannelMonitorFormat'
import { formatDateTime } from '@/utils/format'
import { accountSearchLink, useMonitorDiagnosticLabels } from './useMonitorDiagnostics'

type AffectedMonitor = { id: number; name: string }

defineProps<{
  accounts: (MonitorAccountAttribution & { affected_monitors?: AffectedMonitor[] })[]
  unstable?: boolean
}>()

defineEmits<{ (e: 'diagnose', monitor: AffectedMonitor): void }>()

const { t } = useI18n()
const { text, accountLabel } = useMonitorDiagnosticLabels()
const { formatPercent } = useChannelMonitorFormat()
</script>
