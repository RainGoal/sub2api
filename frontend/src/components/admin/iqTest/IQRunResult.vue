<template>
  <section class="min-w-0 space-y-3">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
      <span class="font-semibold">#{{ run.id }}</span>
      <span>{{ run.requested_model }}</span>
      <span :class="run.status === 'success' ? 'text-emerald-700 dark:text-emerald-400' : run.status === 'running' ? 'text-gray-500 dark:text-gray-400' : 'text-red-700 dark:text-red-400'">{{ t('admin.iqTests.statuses.' + run.status) }}</span>
      <span v-if="run.admin_verdict" class="rounded-md bg-primary-50 px-2 py-0.5 text-xs font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300">
        {{ t('admin.iqTests.adminVerdictValue', { verdict: t('admin.iqTests.verdicts.' + run.admin_verdict) }) }}
      </span>
      <span v-if="reasoningEffort" class="rounded-md bg-gray-100 px-2 py-0.5 text-xs font-medium text-gray-700 dark:bg-dark-700 dark:text-gray-200">
        {{ t('admin.iqTests.reasoningEffortLabel', { effort: reasoningEffort }) }}
      </span>
    </div>
    <dl class="grid grid-cols-2 divide-x divide-gray-200 rounded-lg border border-gray-200 text-sm sm:grid-cols-4 dark:divide-dark-600 dark:border-dark-600">
      <div v-for="metric in metrics" :key="metric.label" class="min-w-0 px-3 py-2">
        <dt class="text-xs text-gray-500 dark:text-gray-400">{{ metric.label }}</dt>
        <dd class="break-words font-medium tabular-nums">{{ metric.value }}</dd>
      </div>
    </dl>
    <p v-if="run.error_message" class="break-words text-sm text-red-700 dark:text-red-400" role="status">{{ run.error_message }}</p>
    <section v-if="run.auto_score != null || run.auto_verdict" class="space-y-2 rounded-lg border border-gray-200 p-3 dark:border-dark-600">
      <div class="flex flex-wrap items-center gap-2">
        <h3 class="text-sm font-semibold">{{ t('admin.iqTests.autoScore') }}</h3>
        <span class="text-lg font-semibold tabular-nums">{{ formatScore(run.auto_score) }}</span>
        <IQVerdictBadge :verdict="run.auto_verdict" />
      </div>
      <div v-if="run.baseline_score != null" class="flex flex-wrap gap-x-3 gap-y-1 text-sm text-gray-700 dark:text-gray-300">
        <span>{{ t('admin.iqTests.baselineScore', { score: formatScore(run.baseline_score) }) }}</span>
        <span v-if="run.baseline_delta != null" class="tabular-nums" :class="{ 'text-amber-800 dark:text-amber-300': run.baseline_delta < 0 }">
          {{ t('admin.iqTests.baselineDelta', { score: n(run.baseline_delta, { maximumFractionDigits: 1, signDisplay: 'exceptZero' }) }) }}
        </span>
      </div>
      <p v-if="degradationReason" class="break-words text-sm text-amber-800 dark:text-amber-300">{{ degradationReason }}</p>
    </section>
    <details v-if="run.rule_details?.length" class="rounded-lg border border-gray-200 p-3 text-sm dark:border-dark-600">
      <summary class="cursor-pointer font-medium">{{ t('admin.iqTests.ruleScoring') }} · {{ formatScore(run.rule_score) }}</summary>
      <ul class="mt-2 space-y-2">
        <li v-for="(detail, index) in run.rule_details" :key="index" class="flex items-start gap-2">
          <span :class="detail.passed ? 'text-emerald-700 dark:text-emerald-400' : 'text-red-700 dark:text-red-400'">
            <span aria-hidden="true">{{ detail.passed ? '✓' : '✗' }}</span>
            <span class="sr-only">{{ t(detail.passed ? 'admin.iqTests.rulePassed' : 'admin.iqTests.ruleFailed') }}</span>
          </span>
          <span class="min-w-0 break-words"><span class="font-medium">{{ ruleLabel(detail.rule) }}</span> · {{ detail.detail }}</span>
        </li>
      </ul>
    </details>
    <section v-if="run.status === 'success' || (run.judge_status && run.judge_status !== 'skipped')" class="space-y-2 rounded-lg border border-gray-200 p-3 dark:border-dark-600">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <h3 class="text-sm font-semibold">{{ t('admin.iqTests.judgePanel') }}</h3>
        <button v-if="run.status === 'success'" type="button" class="btn btn-secondary btn-sm" :disabled="judging || submitting" @click="rejudge">
          {{ t('admin.iqTests.rejudge') }}
        </button>
      </div>
      <div class="flex flex-wrap items-center gap-2 text-sm">
        <span role="status" class="rounded-md bg-gray-100 px-2 py-0.5 text-xs font-medium text-gray-700 dark:bg-dark-700 dark:text-gray-200">
          {{ t('admin.iqTests.judgeStatuses.' + (run.judge_status ?? 'skipped')) }}
        </span>
        <span v-if="run.judge_model" class="break-all">{{ run.judge_model }}</span>
        <span v-if="run.judge_score != null" class="font-medium tabular-nums">{{ t('admin.iqTests.judgeScore', { score: formatScore(run.judge_score) }) }}</span>
      </div>
      <div v-if="run.judge_dimensions && Object.keys(run.judge_dimensions).length" class="flex flex-wrap gap-2">
        <span v-for="(value, dimension) in run.judge_dimensions" :key="dimension"
          class="break-all rounded-md bg-primary-50 px-2 py-0.5 text-xs tabular-nums text-primary-800 dark:bg-primary-900/30 dark:text-primary-300">
          {{ dimension }} · {{ formatScore(value) }}
        </span>
      </div>
      <p v-if="run.judge_summary" class="break-words text-sm">{{ run.judge_summary }}</p>
      <p v-if="run.judge_error" class="break-words text-sm text-red-700 dark:text-red-400" role="status">{{ run.judge_error }}</p>
      <p v-if="actionError || refreshError" class="break-words text-sm text-red-700 dark:text-red-400" role="alert">{{ actionError || refreshError }}</p>
    </section>
    <IQResultPreview :text="run.response_text" :artifact="run.extracted_artifact" :mime="run.artifact_mime" :mode="run.prompt_snapshot?.render_mode" />
    <details v-if="run.thinking_text" class="text-sm">
      <summary class="cursor-pointer">{{ t('admin.iqTests.thinking') }}</summary>
      <pre class="mt-2 max-h-64 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-800">{{ run.thinking_text }}</pre>
    </details>
  </section>
</template>

<script setup lang="ts">
import { useDocumentVisibility, useIntervalFn } from '@vueuse/core'
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import IQResultPreview from './IQResultPreview.vue'
import IQVerdictBadge from './IQVerdictBadge.vue'
import { iqJudgeIsActive, iqTestsAPI, type IQRun } from '@/api/admin/iqTests'
import { extractApiErrorMessage } from '@/utils/apiError'

const props = defineProps<{ run: IQRun }>()
const emit = defineEmits<{ 'judge-updated': [run: IQRun] }>()
const { t, n, te } = useI18n()
const run = shallowRef(props.run)
const visibility = useDocumentVisibility()
const submitting = ref(false)
const actionError = ref('')
const refreshError = ref('')
const refreshUnavailable = ref(false)
const judging = computed(() => iqJudgeIsActive(run.value.judge_status))
let request: AbortController | undefined
let mounted = true
const { pause, resume } = useIntervalFn(refresh, 4000, { immediate: false })

watch(() => props.run, incoming => {
  if (run.value.id !== incoming.id) {
    request?.abort()
    request = undefined
    actionError.value = ''
    refreshError.value = ''
    refreshUnavailable.value = false
    submitting.value = false
  }
  run.value = incoming
})
watch(() => judging.value && visibility.value !== 'hidden' && !refreshUnavailable.value, active => {
  if (active) resume()
  else pause()
}, { immediate: true })
onBeforeUnmount(() => {
  mounted = false
  pause()
  request?.abort()
})

function applyJudgeUpdate(updated: IQRun) {
  if (!mounted || run.value.id !== updated.id) return
  const wasActive = judging.value
  const statusChanged = run.value.judge_status !== updated.judge_status
  run.value = updated
  if (statusChanged || !wasActive) emit('judge-updated', updated)
}

async function refresh() {
  if (request) return
  const controller = new AbortController()
  request = controller
  try {
    const updated = await iqTestsAPI.getRun(run.value.id, controller.signal)
    if (!controller.signal.aborted) {
      refreshError.value = ''
      applyJudgeUpdate(updated)
    }
  } catch (err) {
    if (controller.signal.aborted) return
    refreshError.value = extractApiErrorMessage(err, t('admin.iqTests.judgeRefreshError'))
    if (err && typeof err === 'object' && 'status' in err && (err.status === 403 || err.status === 404)) {
      refreshUnavailable.value = true
    }
  } finally {
    if (request === controller) request = undefined
  }
}

async function rejudge() {
  if (run.value.status !== 'success' || judging.value || submitting.value) return
  const id = run.value.id
  submitting.value = true
  actionError.value = ''
  refreshError.value = ''
  refreshUnavailable.value = false
  try {
    applyJudgeUpdate(await iqTestsAPI.rejudgeRun(id))
  } catch (err) {
    if (!mounted || run.value.id !== id) return
    if (err && typeof err === 'object' && 'status' in err && err.status === 409) {
      await refresh()
      return
    }
    actionError.value = extractApiErrorMessage(err, t('admin.iqTests.rejudgeError'))
  } finally {
    if (run.value.id === id) submitting.value = false
  }
}

const reasoningEffort = computed(() => {
  const effort = run.value.prompt_snapshot?.reasoning_effort
  if (!effort) return ''
  const key = 'admin.iqTests.efforts.' + effort
  return te(key) ? t(key) : effort
})
const dash = '\u2013'
const formatScore = (score?: number | null) => score == null ? dash : n(score, { maximumFractionDigits: 1 })
const degradationReason = computed(() => {
  const result = run.value
  if (!result.degradation_reason) return ''
  const passScore = result.prompt_snapshot?.pass_score ?? 60
  if (result.auto_score != null && result.auto_score < passScore) {
    return t('admin.iqTests.belowPassScore', { score: formatScore(passScore - result.auto_score) })
  }
  if (result.baseline_delta != null && result.baseline_delta <= -20) {
    return t('admin.iqTests.baselineDecrease', { score: formatScore(-result.baseline_delta) })
  }
  return result.degradation_reason
})
function ruleLabel(rule: string) {
  const key = 'admin.iqTests.rules.' + rule
  return te(key) ? t(key) : rule
}
const ms = (value?: number | null) => value == null ? dash : t('admin.iqTests.milliseconds', { value: n(value) })
const metrics = computed(() => [
  { label: t('admin.iqTests.firstToken'), value: ms(run.value.first_token_ms) },
  { label: t('admin.iqTests.latency'), value: ms(run.value.latency_ms) },
  { label: t('admin.iqTests.outputChars'), value: run.value.output_chars == null ? dash : n(run.value.output_chars) },
  { label: t('admin.iqTests.format'), value: run.value.status === 'running' || run.value.format_valid == null ? dash : t(run.value.format_valid ? 'admin.iqTests.valid' : 'admin.iqTests.invalid') }
])
</script>
