<template>
  <p v-if="!diagnostic" class="text-xs text-gray-500 dark:text-gray-400">{{ text('missing') }}</p>

  <div v-else class="space-y-4 text-sm text-gray-800 dark:text-gray-100">
    <div class="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
      <p class="font-semibold">{{ diagnosticLabel(diagnostic) }}</p>
      <p
        v-if="diagnostic.final_http_status"
        class="text-xs tabular-nums text-gray-600 dark:text-gray-400"
      >
        {{ text('finalHttpStatus', { status: diagnostic.final_http_status }) }}
      </p>
    </div>
    <p
      v-if="diagnostic.external_endpoint"
      class="rounded-md bg-gray-100 px-3 py-2 text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-300"
    >
      {{ text('external') }}
    </p>

    <section v-if="attempts.length || !diagnostic.external_endpoint" class="space-y-2">
      <h4 class="text-xs font-semibold">{{ text('attempts') }}</h4>
      <ol v-if="attempts.length" class="space-y-3">
        <li v-for="attempt in attempts" :key="attempt.seq" class="relative flex min-w-0 items-start gap-3">
          <span
            class="flex size-6 flex-none items-center justify-center rounded-full bg-gray-100 text-xs font-semibold tabular-nums dark:bg-dark-700"
          >{{ attempt.seq }}</span>
          <div class="min-w-0 flex-1 space-y-1">
            <div class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
              <p class="min-w-0 break-words font-medium">
                {{ accountLabel(attempt) }}
                <span class="text-xs font-normal text-gray-500 dark:text-gray-400">
                  · {{ text('priority', { priority: attempt.priority }) }}
                </span>
              </p>
              <p class="text-xs tabular-nums">{{ text('elapsed', { ms: attempt.duration_ms }) }}</p>
            </div>
            <div class="h-1.5 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700" aria-hidden="true">
              <div
                class="h-full rounded-full"
                :class="outcomeBars[attempt.outcome]"
                :style="{ width: durationPercent(attempt.duration_ms) + '%' }"
              ></div>
            </div>
            <p class="flex flex-wrap items-baseline gap-x-2 gap-y-1 text-xs text-gray-600 dark:text-gray-400">
              <span :class="outcomeLabels[attempt.outcome]">
                {{
                  attempt.outcome === 'probe_timeout'
                    ? text('timeout', { seconds: diagnostic.attempt_timeout_ms / 1000 })
                    : attemptLabel(attempt)
                }}
              </span>
              <span v-if="attempt.status_code">{{ text('httpStatus', { status: attempt.status_code }) }}</span>
              <span v-if="attempt.failover_triggered">{{ text('switched') }}</span>
            </p>
          </div>
        </li>
      </ol>
      <p v-else class="text-xs text-gray-500 dark:text-gray-400">{{ text('noAttempts') }}</p>
    </section>

    <details
      v-if="diagnostic.pool_snapshot"
      class="rounded-md border border-gray-200 p-3 text-xs dark:border-dark-600"
    >
      <summary class="cursor-pointer font-medium">
        {{ text('historicalPool') }}
        <span class="ml-1 font-normal text-gray-500 dark:text-gray-400">
          {{ text('coverageCount', {
            supported: diagnostic.pool_snapshot.model_supported_accounts,
            schedulable: diagnostic.pool_snapshot.schedulable_accounts,
            total: diagnostic.pool_snapshot.total_accounts,
          }) }}
          <template v-if="diagnostic.pool_snapshot.eligible_accounts != null">
            · {{ text('beforeIsolation', { count: diagnostic.pool_snapshot.eligible_accounts }) }}
            <template v-if="diagnostic.pool_snapshot.after_timeout != null">
              · {{ text('isolated', { count: diagnostic.pool_snapshot.eligible_accounts - diagnostic.pool_snapshot.after_timeout }) }}
              · {{ text('eligible', { count: diagnostic.pool_snapshot.after_timeout }) }}
            </template>
            <template v-else> · {{ text(diagnostic.pool_snapshot.timeout_checked === false ? 'unknownIsolation' : 'legacyIsolation') }}</template>
          </template>
        </span>
      </summary>
      <MonitorDiagnosticAccountList
        class="mt-3"
        :title="text('excluded')"
        :accounts="filteredAccounts"
      />
    </details>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { MonitorProbeAttempt, MonitorProbeDiagnostic, MonitorProbeOutcome } from '@/api/admin/channelMonitorDiagnostics'
import MonitorDiagnosticAccountList from './MonitorDiagnosticAccountList.vue'
import { useMonitorDiagnosticLabels } from './useMonitorDiagnostics'

const props = defineProps<{ diagnostic?: MonitorProbeDiagnostic | null }>()
const { text, accountLabel, diagnosticLabel } = useMonitorDiagnosticLabels()
const attempts = computed(() => [...(props.diagnostic?.attempts ?? [])].sort((a, b) => a.seq - b.seq))
const filteredAccounts = computed(() => {
  const pool = props.diagnostic?.pool_snapshot
  return [
    ...(pool?.filtered_disabled ?? []),
    ...(pool?.filtered_model_unsupported ?? []),
    ...(pool?.filtered_cooldown ?? []),
    ...(pool?.filtered_timeout ?? []),
  ]
})

const outcomeBars: Record<MonitorProbeOutcome, string> = {
  success: 'bg-emerald-500',
  probe_timeout: 'bg-amber-500',
  upstream_error: 'bg-red-500',
  local_error: 'bg-red-500',
}

const outcomeLabels: Record<MonitorProbeOutcome, string> = {
  success: 'font-medium text-emerald-700 dark:text-emerald-300',
  probe_timeout: 'font-medium text-amber-800 dark:text-amber-300',
  upstream_error: 'font-medium text-red-700 dark:text-red-300',
  local_error: 'font-medium text-red-700 dark:text-red-300',
}

function attemptLabel(attempt: MonitorProbeAttempt) {
  if (attempt.error_type === 'upstream_transport' || attempt.error_type === 'client_canceled') {
    return text('attemptErrors.' + attempt.error_type)
  }
  return text('outcomes.' + attempt.outcome)
}

function durationPercent(ms: number) {
  if (ms <= 0) return 0
  const total = Math.max(props.diagnostic?.total_latency_ms ?? 0, ms)
  return Math.max(1, Math.round((ms / total) * 100))
}
</script>
