<template>
  <section class="min-w-0 space-y-3">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
      <span class="font-semibold">#{{ run.id }}</span>
      <span>{{ run.requested_model }}</span>
      <span :class="run.status === 'success' ? 'text-emerald-700 dark:text-emerald-400' : run.status === 'running' ? 'text-gray-500 dark:text-gray-400' : 'text-red-700 dark:text-red-400'">{{ t('admin.iqTests.statuses.' + run.status) }}</span>
      <span v-if="run.admin_verdict" class="text-primary-700 dark:text-primary-300">{{ t('admin.iqTests.verdicts.' + run.admin_verdict) }}</span>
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
    <IQResultPreview :text="run.response_text" :artifact="run.extracted_artifact" :mime="run.artifact_mime" :mode="run.prompt_snapshot?.render_mode" />
    <details v-if="run.thinking_text" class="text-sm">
      <summary class="cursor-pointer">{{ t('admin.iqTests.thinking') }}</summary>
      <pre class="mt-2 max-h-64 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-800">{{ run.thinking_text }}</pre>
    </details>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import IQResultPreview from './IQResultPreview.vue'
import type { IQRun } from '@/api/admin/iqTests'

const props = defineProps<{ run: IQRun }>()
const { t, n, te } = useI18n()
const reasoningEffort = computed(() => {
  const effort = props.run.prompt_snapshot?.reasoning_effort
  if (!effort) return ''
  const key = 'admin.iqTests.efforts.' + effort
  return te(key) ? t(key) : effort
})
const dash = '\u2013'
const ms = (value?: number | null) => value == null ? dash : t('admin.iqTests.milliseconds', { value: n(value) })
const metrics = computed(() => [
  { label: t('admin.iqTests.firstToken'), value: ms(props.run.first_token_ms) },
  { label: t('admin.iqTests.latency'), value: ms(props.run.latency_ms) },
  { label: t('admin.iqTests.outputChars'), value: props.run.output_chars == null ? dash : n(props.run.output_chars) },
  { label: t('admin.iqTests.format'), value: props.run.status === 'running' || props.run.format_valid == null ? dash : t(props.run.format_valid ? 'admin.iqTests.valid' : 'admin.iqTests.invalid') }
])
</script>
