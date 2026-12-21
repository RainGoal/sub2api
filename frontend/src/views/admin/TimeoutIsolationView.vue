<template>
  <AppLayout class="timeout-monitor">
    <div class="space-y-4 text-sm">
      <header class="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h1 class="text-xl font-semibold lg:hidden">{{ label('title') }}</h1>
          <p class="mt-1 text-xs text-gray-600 dark:text-gray-400">{{ label('statsHint') }}</p>
        </div>
        <button type="button" class="btn btn-secondary btn-sm gap-2" :disabled="busy" @click="load(filter)">
          <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
          {{ t('common.refresh') }}
        </button>
      </header>

      <div v-if="result?.stats.protected_count !== undefined" class="flex gap-1 border-b border-gray-200 dark:border-dark-700">
        <button v-for="tab in ['cases', 'protection'] as const" :key="tab" type="button" :data-tab="tab"
          class="border-b-2 px-3 py-2 font-medium" :disabled="busy" :aria-pressed="view === tab"
          :class="view === tab ? 'border-primary-500 text-primary-700 dark:text-primary-300' : 'border-transparent text-gray-600 dark:text-gray-400'"
          @click="switchTab(tab)">{{ label(tab) }}</button>
      </div>
      <form class="flex flex-wrap items-end gap-3" @submit.prevent="search">
        <label class="min-w-0 flex-1 sm:max-w-44">
          <span class="input-label">{{ label('groupId') }}</span>
          <input v-model.number="draft.group_id" type="number" name="group_id" class="input" min="1" />
        </label>
        <label class="min-w-0 flex-1 sm:max-w-44">
          <span class="input-label">{{ label('accountId') }}</span>
          <input v-model.number="draft.account_id" type="number" name="account_id" class="input" min="1" />
        </label>
        <label v-if="view === 'protection'" class="w-full sm:w-auto">
          <span class="input-label">{{ label('decision') }}</span>
          <select v-model="decision" name="decision" class="input">
            <option :value="undefined">{{ t('common.all') }}</option>
            <option value="min_available">{{ label('protected') }}</option>
            <option value="capacity_unknown">{{ label('unknownCapacity') }}</option>
          </select>
        </label>
        <label v-else class="w-full sm:w-auto">
          <span class="input-label">{{ label('isolationStatus') }}</span>
          <select v-model="draft.status" name="status" class="input">
            <option :value="undefined">{{ t('common.all') }}</option>
            <option v-for="item in statuses" :key="item" :value="item">{{ label('status.' + item) }}</option>
          </select>
        </label>
        <button type="submit" class="btn btn-primary" :disabled="busy">{{ t('common.search') }}</button>
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="reset">{{ t('common.reset') }}</button>
      </form>

      <p v-if="loading" role="status" class="py-6 text-center">{{ t('common.loading') }}</p>
      <p v-else-if="error" role="alert" class="text-red-700 dark:text-red-400">{{ error }}</p>
      <template v-else-if="view === 'protection' && protection">
        <p v-if="!protection.items.length" class="py-6 text-center text-gray-600 dark:text-gray-400">{{ label('noProtection') }}</p>
        <article v-for="row in protection.items" :key="row.id" class="card space-y-3 break-words p-4">
          <header class="flex flex-wrap items-center gap-2">
            <span :class="row.reason === 'min_available' ? 'badge-primary' : 'badge-warning'">
              {{ label(row.reason === 'min_available' ? 'protected' : 'unknownCapacity') }}
            </span>
            <strong>{{ row.account_name }} #{{ row.account_id }}</strong>
            <span class="text-gray-600 dark:text-gray-400">{{ row.group_name }} #{{ row.group_id }}</span>
            <time class="text-xs text-gray-500 sm:ml-auto dark:text-gray-400">{{ formatDateTime(row.at) }}</time>
          </header>
          <p v-if="row.remaining != null">{{ label('keptHint', {
            model: row.limited_model || row.model, remaining: row.remaining, min: row.min_available
          }) }}</p>
          <p v-else>{{ label('unknownHint') }}</p>
          <p class="text-xs text-gray-600 dark:text-gray-400">
            {{ label('trigger') }} · {{ row.model }} · {{ label('minAvailable') }} {{ row.min_available }}
            <span v-if="row.endpoint"> · {{ row.endpoint }}</span> · {{ label('revision') }} {{ row.revision }}
          </p>
        </article>
        <Pagination v-if="protection.total > protection.page_size" :total="protection.total" :page="protection.page"
          :page-size="protection.page_size" :show-page-size-selector="false" @update:page="changePage" />
      </template>
      <template v-else-if="result">
        <dl class="card grid grid-cols-2 gap-4 p-4 sm:grid-cols-4 xl:grid-cols-9">
          <div v-for="metric in visibleMetrics" :key="metric" class="min-w-0">
            <dt class="text-xs text-gray-600 dark:text-gray-400">{{ label('stats.' + metric) }}</dt>
            <dd class="mt-1 break-words text-lg font-semibold tabular-nums">
              {{ metric === 'probe_cost' ? cost(result.stats[metric]) : n(result.stats[metric] ?? 0) }}
              <span v-if="metric === 'saved' && result.stats.switches" class="text-xs font-medium text-emerald-700 dark:text-emerald-300">
                {{ percent(result.stats.saved, result.stats.switches) }}
              </span>
              <span v-if="metric === 'relapses' && result.stats.recovered" class="text-xs font-medium text-amber-700 dark:text-amber-300">
                {{ percent(result.stats.relapses, result.stats.recovered) }}
              </span>
            </dd>
          </div>
        </dl>

        <div class="flex flex-wrap items-center justify-between gap-2">
          <p class="text-xs text-gray-600 dark:text-gray-400">{{ label('scope') }}</p>
          <label v-if="result.items.length" class="flex items-center gap-2 text-xs">
            {{ label('reasonFilter') }}
            <input v-model.trim="keyword" type="search" class="input w-36" name="reason" />
          </label>
        </div>
        <p v-if="!rows.length" class="card p-8 text-center text-gray-600 dark:text-gray-400">
          {{ label(result.items.length ? 'noMatches' : 'empty') }}
        </p>
        <article v-for="row in rows" :key="row.id" class="card space-y-3 break-words p-4">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex min-w-0 flex-wrap items-center gap-2">
              <h2 class="min-w-0 font-semibold">{{ row.account_name }} #{{ row.account_id }}</h2>
              <span class="text-gray-600 dark:text-gray-400">{{ row.group_name }} #{{ row.group_id }}</span>
              <span class="badge" :class="badges[row.status]">{{ label('status.' + row.status) }}</span>
              <span class="badge" :class="row.schedulable ? 'badge-success' : 'badge-gray'">
                {{ label(row.schedulable ? 'available' : 'unavailable') }}
              </span>
            </div>
            <button type="button" class="font-medium text-primary-700 hover:underline dark:text-primary-300"
              :disabled="busy" @click="selected = row.id">{{ label('timeline') }} #{{ row.id }}</button>
          </div>
          <dl class="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
            <div class="min-w-0">
              <dt class="text-xs text-gray-600 dark:text-gray-400">{{ label('trigger') }}</dt>
              <dd>{{ label('failures', { count: row.failures }) }} · {{ row.model || '–' }} {{ row.effort }}</dd>
              <dd v-if="row.reason" class="text-xs">{{ reason(probeInfo(row.reason).reason || 'probe_pass') }}</dd>
            </div>
            <div>
              <dt class="text-xs text-gray-600 dark:text-gray-400">{{ label('started') }}</dt>
              <dd>{{ formatDateTime(row.started_at) }}</dd>
              <dd class="text-xs">{{ duration(row) }}</dd>
            </div>
            <div>
              <dt class="text-xs text-gray-600 dark:text-gray-400">{{ label('progress') }}</dt>
              <dd class="flex items-center gap-2 tabular-nums">
                <span>{{ row.passes }} / {{ row.required_passes || '–' }}</span>
                <progress v-if="row.required_passes > 0" class="h-1.5 w-20 accent-primary-600" :aria-label="label('progress')"
                  :max="row.required_passes" :value="row.passes"></progress>
              </dd>
              <dd class="text-xs">{{ label('probes', { count: row.probes }) }}
                <span v-if="row.last_ms > 0"> · {{ label('last') }} {{ row.last_ms }} ms</span>
              </dd>
            </div>
            <div>
              <dt class="text-xs text-gray-600 dark:text-gray-400">{{ label(row.status === 'released' ? 'releasedAt' : 'nextAt') }}</dt>
              <dd>{{ formatDateTime(row.released_at || row.next_at) || '–' }}</dd>
            </div>
          </dl>
          <div v-if="row.blockers?.length || row.status !== 'released'"
            class="flex flex-wrap items-center justify-between gap-2 border-t border-gray-100 pt-3 dark:border-dark-700">
            <p v-if="row.blockers?.length" class="text-xs text-amber-800 dark:text-amber-300">
              {{ label('restrictions') }} · {{ row.blockers.map(reason).join(' · ') }}
            </p>
            <div v-if="row.status !== 'released'" class="ml-auto flex flex-wrap gap-2">
              <button v-for="action in actions(row.status)" :key="action" type="button" :data-action="action"
                class="btn btn-sm" :class="action === 'release' ? 'btn-primary' : 'btn-secondary'"
                :disabled="busy" @click="applyAction(row.id, action)">
                {{ pending?.id === row.id && pending.action === action ? t('common.processing') : label('actions.' + action) }}
              </button>
            </div>
          </div>
        </article>
        <Pagination v-if="result.total > result.page_size" :total="result.total" :page="result.page"
          :page-size="result.page_size" :show-page-size-selector="false" @update:page="changePage" />
      </template>
    </div>
    <TimeoutTimeline v-if="selected" :id="selected" @close="selected = undefined" />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import {
  timeoutIsolationAPI, type TimeoutAction, type TimeoutCase, type TimeoutFilter, type TimeoutPage, type TimeoutStatus,
  type ProtectionPage, type ProtectionReason
} from '@/api/admin/timeoutIsolation'
import TimeoutTimeline from '@/components/admin/timeoutIsolation/TimeoutTimeline.vue'
import { useTimeoutLabels } from '@/components/admin/timeoutIsolation/useTimeoutLabels'
import Pagination from '@/components/common/Pagination.vue'
import Icon from '@/components/icons/Icon.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import { useAppStore } from '@/stores/app'
import { formatDateTime } from '@/utils/format'

const { t, n } = useI18n()
const { label, reason, message, cost, probeInfo } = useTimeoutLabels()
const app = useAppStore()
const route = useRoute()
const statuses = ['active', 'paused', 'manual', 'released'] as const
const badges = { active: 'badge-warning', paused: 'badge-gray', manual: 'badge-danger', released: 'badge-primary' }
const metrics = ['timeouts', 'switches', 'saved', 'isolated', 'recovered', 'relapses', 'protected_count', 'capacity_unknown_count', 'probe_cost'] as const
const draft = ref<Omit<TimeoutFilter, 'page' | 'page_size'>>({
  group_id: Number(route.query.group_id) || undefined,
  account_id: Number(route.query.account_id) || undefined
})
const filter = ref<TimeoutFilter>({ page: 1, page_size: 20 })
const view = ref<'cases' | 'protection'>('cases')
const decision = ref<ProtectionReason>()
const protection = ref<ProtectionPage>()
let appliedDecision: ProtectionReason | undefined
const keyword = ref('')
const result = ref<TimeoutPage>()
const visibleMetrics = computed(() => metrics.filter(metric => result.value?.stats[metric] !== undefined))
const selected = ref<number>()
const pending = ref<{ id: number; action: TimeoutAction }>()
const loading = ref(false)
const busy = computed(() => loading.value || !!pending.value)
const error = ref('')
const now = ref(Date.now())
const rows = computed(() => (result.value?.items ?? []).filter(row => {
  if (!keyword.value) return true
  return [row.reason, ...(row.blockers ?? [])].some(code => code &&
    (code + ' ' + reason(probeInfo(code).reason || 'probe_pass')).toLowerCase().includes(keyword.value.toLowerCase()))
}))

function percent(part: number, total: number) {
  return n(part / total, { style: 'percent', maximumFractionDigits: 1 })
}

function duration(row: TimeoutCase) {
  const end = row.released_at ? Date.parse(row.released_at) : now.value
  const seconds = Math.max(0, Math.floor((end - Date.parse(row.started_at)) / 1000))
  return label('duration', { minutes: Math.floor(seconds / 60), seconds: seconds % 60 })
}

function actions(status: TimeoutStatus): TimeoutAction[] {
  if (status === 'active') return ['retest', 'pause', 'release']
  if (status === 'paused') return ['retest', 'resume', 'release']
  return status === 'manual' ? ['retest', 'release'] : []
}

function switchTab(next: 'cases' | 'protection') {
  if (busy.value || view.value === next) return
  view.value = next
  search()
}

function search() {
  if (busy.value) return
  keyword.value = ''
  appliedDecision = decision.value
  void load({
    group_id: draft.value.group_id || undefined, account_id: draft.value.account_id || undefined,
    status: draft.value.status, page: 1, page_size: filter.value.page_size
  })
}

function reset() {
  decision.value = undefined
  draft.value = {}
  search()
}

function changePage(page: number) {
  if (!busy.value) void load({ ...filter.value, page })
}

async function load(params: TimeoutFilter) {
  if (loading.value) return
  filter.value = params
  loading.value = true
  error.value = ''
  try {
    if (view.value === 'protection') {
      const { group_id, account_id, page, page_size } = params
      const query = { group_id, account_id, page, page_size, reason: appliedDecision }
      const data = await timeoutIsolationAPI.protection(query)
      const last = Math.max(1, Math.ceil(data.total / page_size))
      if (last < page) {
        filter.value = { ...params, page: last }
        protection.value = await timeoutIsolationAPI.protection({ ...query, page: last })
      } else {
        protection.value = data
      }
      return
    }
    let data = await timeoutIsolationAPI.list(params)
    const last = Math.max(1, Math.ceil(data.total / params.page_size))
    if (last < params.page) {
      filter.value = { ...params, page: last }
      data = await timeoutIsolationAPI.list(filter.value)
    }
    result.value = data
    now.value = Date.now()
  } catch (err) {
    error.value = message(err)
  } finally {
    loading.value = false
  }
}

async function applyAction(id: number, action: TimeoutAction) {
  if (busy.value) return
  pending.value = { id, action }
  try {
    const response = await timeoutIsolationAPI.action(id, action)
    if (!response.success) throw new Error(label('actionError'))
    app.showSuccess(label('done.' + action))
  } catch (err) {
    app.showError(message(err, 'actionError'))
  } finally {
    await load(filter.value)
    pending.value = undefined
  }
}

onMounted(search)
</script>

<style scoped>
/* Drop the desktop sidebar offset immediately when the sidebar becomes an overlay. */
@media (max-width: 1023px) {
  .timeout-monitor :deep(.app-layout-content) {
    margin-left: 0;
  }

  .timeout-monitor :deep(.app-layout-content),
  .timeout-monitor :deep(.sidebar.-translate-x-full) {
    transition: none;
  }
}
</style>
