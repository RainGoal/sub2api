<template>
  <section aria-labelledby="iq-overview-title" class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
    <h2 id="iq-overview-title" class="text-sm font-semibold">{{ t('admin.iqTests.groupOverview') }}</h2>
    <p v-if="error" class="text-sm text-red-700 dark:text-red-400" role="alert">{{ error }}</p>
    <p v-else-if="loading && !items.length" class="text-sm text-gray-500 dark:text-gray-400" role="status">{{ t('common.loading') }}</p>
    <p v-else-if="!items.length" class="text-sm text-gray-500 dark:text-gray-400">{{ t('admin.iqTests.noOverview') }}</p>
    <ul v-if="items.length" class="grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
      <li v-for="item in items" :key="item.latest_run_id" class="min-w-0">
        <button type="button" class="w-full space-y-2 rounded-lg border border-gray-200 p-3 text-left transition-colors hover:border-primary-500 hover:bg-gray-50 focus-visible:ring-2 focus-visible:ring-primary-500 dark:border-dark-600 dark:hover:border-primary-500 dark:hover:bg-dark-800"
          @click="emit('select', item)">
          <span class="flex flex-wrap items-start justify-between gap-2">
            <span class="min-w-0">
              <span class="block break-words text-sm font-medium">{{ t('admin.iqTests.groupTarget', { id: item.group_id }) }} · {{ item.requested_model }}</span>
              <span class="block break-words text-xs text-gray-600 dark:text-gray-400">{{ item.prompt_name }}</span>
            </span>
            <IQVerdictBadge :verdict="item.effective_verdict" :alert="item.alert"
              :label="item.effective_verdict === 'degraded' ? 'admin.iqTests.suspectedDegradation' : undefined" />
          </span>
          <span class="flex flex-wrap items-end justify-between gap-2">
            <span class="text-xl font-semibold tabular-nums" :aria-label="t('admin.iqTests.latestScore', { score: formatScore(item.latest_score) })">{{ formatScore(item.latest_score) }}</span>
            <span v-if="item.average_score != null" class="text-xs tabular-nums text-gray-600 dark:text-gray-400">
              {{ t('admin.iqTests.recentAverage', { score: formatScore(item.average_score) }) }}
            </span>
            <span v-if="item.baseline_delta != null" class="text-xs tabular-nums"
              :class="item.baseline_delta < 0 ? 'text-amber-800 dark:text-amber-300' : 'text-gray-600 dark:text-gray-400'">
              {{ t('admin.iqTests.baselineDelta', { score: formatDelta(item.baseline_delta) }) }}
            </span>
          </span>
          <span v-if="item.scores.length" class="flex h-7 items-end gap-1" role="img"
            :aria-label="t('admin.iqTests.scoreHistory', { scores: item.scores.map(point => formatScore(point.score)).join(', ') })">
            <span v-for="(point, index) in item.scores" :key="index" class="max-w-7 flex-1 rounded-sm"
              :class="point.score == null ? 'bg-gray-200 dark:bg-dark-600' : 'bg-primary-500/70 dark:bg-primary-400/70'"
              :style="{ height: Math.max(point.score ?? 0, 8) + '%' }"
              :title="t('admin.iqTests.scoreAt', { score: formatScore(point.score), date: d(new Date(point.finished_at)) })" />
          </span>
          <span v-if="item.consecutive_degraded > 0" class="block text-xs text-amber-800 dark:text-amber-300">
            {{ t('admin.iqTests.consecutiveDegraded', { count: item.consecutive_degraded }) }}
          </span>
        </button>
      </li>
    </ul>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { IQGroupOverviewItem } from '@/api/admin/iqTests'
import IQVerdictBadge from './IQVerdictBadge.vue'

defineProps<{ items: IQGroupOverviewItem[]; loading: boolean; error: string }>()
const emit = defineEmits<{ select: [item: IQGroupOverviewItem] }>()
const { d, n, t } = useI18n()
const formatScore = (score: number | null) => score == null ? '–' : n(score, { maximumFractionDigits: 1 })
const formatDelta = (score: number) => n(score, { maximumFractionDigits: 1, signDisplay: 'exceptZero' })
</script>
