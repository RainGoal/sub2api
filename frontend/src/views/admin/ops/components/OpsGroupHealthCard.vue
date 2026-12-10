<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { OpsGroupHealthItem, OpsGroupHealthResponse } from '@/api/admin/ops'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import Icon from '@/components/icons/Icon.vue'
import { platformBadgeLightClass, platformLabel } from '@/utils/platformColors'
import { getSLAThresholdLevel, getThresholdColorClass } from '../utils/opsFormatters'

const props = defineProps<{
  health: OpsGroupHealthResponse | null
  loading: boolean
  error: boolean
  slaThreshold?: number | null
  pinnedGroupIds: number[]
  pinSaving: boolean
}>()

const emit = defineEmits<{
  focus: [item: OpsGroupHealthItem]
  errors: [item: OpsGroupHealthItem]
  'toggle-pin': [groupId: number]
  retry: []
}>()

const { t, locale } = useI18n()
const integerFormat = computed(() => new Intl.NumberFormat(locale.value))
const percentFormat = computed(() => new Intl.NumberFormat(locale.value, {
  style: 'percent',
  minimumFractionDigits: 2,
  maximumFractionDigits: 2
}))
const impactFormat = computed(() => new Intl.NumberFormat(locale.value, {
  signDisplay: 'exceptZero',
  minimumFractionDigits: 2,
  maximumFractionDigits: 2
}))

type SortOrder = 'drag' | 'sla' | 'errors' | 'requests' | 'pinned'
const sortOrder = ref<SortOrder>('drag')
const minRequests = ref(10)
const onlyAbnormal = ref(false)
const onlyPinned = ref(false)
const search = ref('')

const pinnedGroups = computed(() => new Set(props.pinnedGroupIds))
const matchingRows = computed(() => {
  const query = search.value.trim().toLocaleLowerCase()
  return (props.health?.items ?? []).filter((row) => {
    if (onlyPinned.value && !isPinned(row)) return false
    if (onlyAbnormal.value && row.error_count_sla === 0 && slaLevel(row) !== 'critical') return false
    return groupName(row).toLocaleLowerCase().includes(query)
  })
})
const visibleRows = computed(() =>
  matchingRows.value.filter((row) => row.request_count_sla >= minRequests.value).sort(compareRows)
)
const lowSampleCount = computed(() => matchingRows.value.length - visibleRows.value.length)

function groupName(row: OpsGroupHealthItem): string {
  return row.group_name || `#${row.group_id}`
}

function isPinned(row: OpsGroupHealthItem): boolean {
  return pinnedGroups.value.has(row.group_id)
}

function slaLevel(row: OpsGroupHealthItem) {
  return getSLAThresholdLevel(row.request_count_sla > 0 ? row.sla * 100 : null, props.slaThreshold)
}

function compareRows(a: OpsGroupHealthItem, b: OpsGroupHealthItem): number {
  const drag = b.sla_drag - a.sla_drag
  const errors = b.error_count_sla - a.error_count_sla
  const requests = b.request_count_total - a.request_count_total
  const tieBreak = drag || errors || requests || groupName(a).localeCompare(groupName(b), locale.value)

  switch (sortOrder.value) {
    case 'sla':
      return Number(b.request_count_sla > 0) - Number(a.request_count_sla > 0) || a.sla - b.sla || tieBreak
    case 'errors':
      return errors || tieBreak
    case 'requests':
      return requests || tieBreak
    case 'pinned':
      return Number(isPinned(b)) - Number(isPinned(a)) || tieBreak
    default:
      return tieBreak
  }
}
</script>

<template>
  <section class="card health-card min-w-0 p-4 md:p-5" :aria-busy="loading">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <h3 class="text-sm font-bold text-gray-900 dark:text-white">
        {{ t('admin.ops.groupHealth.title') }}
      </h3>
      <label class="relative w-full sm:w-56">
        <Icon class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400" name="search" size="sm" />
        <input
          v-model="search"
          data-testid="health-search"
          class="input w-full pl-9 text-sm"
          type="search"
          :placeholder="t('admin.ops.groupHealth.search')"
          :aria-label="t('admin.ops.groupHealth.search')"
        />
      </label>
    </div>

    <div class="mt-3 flex flex-wrap items-center gap-x-4 gap-y-2 text-xs text-gray-700 dark:text-gray-200">
      <label class="inline-flex cursor-pointer items-center gap-1.5">
        <input v-model="onlyAbnormal" data-testid="health-only-abnormal" class="rounded border-gray-300 text-primary-600 dark:border-dark-600 dark:bg-dark-800" type="checkbox" />
        {{ t('admin.ops.groupHealth.onlyAbnormal') }}
      </label>
      <label class="inline-flex cursor-pointer items-center gap-1.5">
        <input v-model="onlyPinned" data-testid="health-only-pinned" class="rounded border-gray-300 text-primary-600 dark:border-dark-600 dark:bg-dark-800" type="checkbox" />
        {{ t('admin.ops.groupHealth.onlyPinned') }}
      </label>
      <label class="inline-flex items-center gap-2">
        {{ t('admin.ops.groupHealth.minRequests') }}
        <select v-model.number="minRequests" data-testid="health-min-requests" class="input w-auto py-1.5 text-xs">
          <option :value="0">{{ t('common.all') }}</option>
          <option :value="10">≥10</option>
          <option :value="50">≥50</option>
          <option :value="100">≥100</option>
        </select>
      </label>
      <label class="inline-flex items-center gap-2">
        {{ t('admin.ops.groupHealth.sortBy') }}
        <select v-model="sortOrder" data-testid="health-sort" class="input w-auto py-1.5 text-xs">
          <option value="drag">{{ t('admin.ops.groupHealth.sort.drag') }}</option>
          <option value="sla">{{ t('admin.ops.groupHealth.sort.sla') }}</option>
          <option value="errors">{{ t('admin.ops.groupHealth.sort.errors') }}</option>
          <option value="requests">{{ t('admin.ops.groupHealth.sort.requests') }}</option>
          <option value="pinned">{{ t('admin.ops.groupHealth.sort.pinned') }}</option>
        </select>
      </label>
      <p
        v-if="!loading && !error && lowSampleCount > 0"
        data-testid="health-hidden-count"
        class="text-gray-500 dark:text-gray-400"
        role="status"
      >
        {{ t('admin.ops.groupHealth.lowSample', { count: integerFormat.format(lowSampleCount) }) }}
      </p>
    </div>

    <div v-if="error" class="mt-4 flex flex-wrap items-center justify-between gap-2 rounded-lg bg-red-50 px-3 py-2 text-sm text-red-700 dark:bg-red-900/20 dark:text-red-400" role="alert">
      {{ t('admin.ops.groupHealth.failedToLoad') }}
      <button class="btn btn-secondary btn-sm" type="button" :disabled="loading" @click="emit('retry')">
        {{ t('admin.ops.groupHealth.retry') }}
      </button>
    </div>
    <p v-else-if="loading && !health" class="py-8 text-center text-sm text-gray-500 dark:text-gray-400" role="status">
      {{ t('common.loading') }}
    </p>
    <p v-else-if="visibleRows.length === 0" class="py-8 text-center text-sm text-gray-500 dark:text-gray-400" role="status">
      {{ health?.items.length ? t('admin.ops.groupHealth.noMatches') : t('admin.ops.groupHealth.empty') }}
    </p>
    <div v-else class="mt-4 max-h-[24rem] overflow-auto rounded-lg border border-gray-200 dark:border-dark-700">
      <table class="w-full text-left text-xs text-gray-700 dark:text-gray-200" role="table">
        <caption class="sr-only">{{ t('admin.ops.groupHealth.title') }}</caption>
        <thead class="health-columns hidden bg-gray-50 text-gray-600 dark:bg-dark-800 dark:text-gray-400" role="rowgroup">
          <tr role="row">
            <th scope="col" class="p-3">{{ t('admin.ops.groupHealth.group') }}</th>
            <th scope="col" class="whitespace-nowrap p-3">{{ t('admin.ops.groupHealth.availability') }}</th>
            <th scope="col" class="whitespace-nowrap p-3">{{ t('admin.ops.groupHealth.slaTraffic') }}</th>
            <th scope="col" class="whitespace-nowrap p-3">
              <span class="inline-flex items-center gap-1">
                {{ t('admin.ops.groupHealth.impact') }}
                <HelpTooltip :content="t('admin.ops.groupHealth.impactHint')" />
              </span>
            </th>
            <th scope="col" class="whitespace-nowrap p-3">{{ t('admin.ops.groupHealth.upstream') }}</th>
            <th scope="col" class="p-3"><span class="sr-only">{{ t('common.actions') }}</span></th>
          </tr>
        </thead>
        <tbody class="divide-y divide-gray-100 dark:divide-dark-700" role="rowgroup">
          <tr
            v-for="row in visibleRows"
            :key="row.group_id"
            data-testid="health-row"
            class="health-row grid grid-cols-2 gap-x-3 gap-y-2 p-3 hover:bg-gray-50 dark:hover:bg-dark-800/80 sm:grid-cols-4"
            role="row"
          >
            <th scope="row" role="rowheader" class="health-name col-span-2 min-w-0 font-normal sm:col-span-4">
              <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
                <button
                  class="inline-grid h-8 w-8 shrink-0 place-items-center rounded-md text-lg leading-none transition-colors hover:bg-amber-50 hover:text-amber-600 focus-visible:outline focus-visible:outline-2 focus-visible:outline-primary-500 disabled:opacity-50 dark:hover:bg-amber-500/10 dark:hover:text-amber-400"
                  :class="isPinned(row) ? 'text-amber-600 dark:text-amber-400' : 'text-gray-500 dark:text-gray-400'"
                  data-testid="health-pin"
                  type="button"
                  :aria-label="t('admin.ops.groupHealth.watchGroup', { group: groupName(row) })"
                  :aria-pressed="isPinned(row)"
                  :title="t('admin.ops.groupHealth.watchGroup', { group: groupName(row) })"
                  :disabled="pinSaving"
                  @click="emit('toggle-pin', row.group_id)"
                >
                  <span aria-hidden="true">{{ isPinned(row) ? '★' : '☆' }}</span>
                </button>
                <button
                  data-testid="health-focus"
                  class="min-w-0 break-all text-left font-semibold text-primary-700 hover:underline focus-visible:outline focus-visible:outline-2 focus-visible:outline-primary-500 dark:text-primary-400"
                  type="button"
                  @click="emit('focus', row)"
                >
                  {{ groupName(row) }}
                </button>
                <span
                  v-if="row.platform"
                  class="rounded-md px-1.5 py-0.5 text-[11px] font-medium"
                  :class="platformBadgeLightClass(row.platform)"
                >
                  {{ platformLabel(row.platform) }}
                </span>
              </div>
            </th>
            <td role="cell">
              <div class="health-label text-gray-500 dark:text-gray-400">{{ t('admin.ops.groupHealth.availability') }}</div>
              <span
                data-testid="health-sla"
                class="font-bold tabular-nums"
                :class="row.request_count_sla ? getThresholdColorClass(slaLevel(row)) : 'text-gray-500 dark:text-gray-400'"
              >
                {{ row.request_count_sla ? percentFormat.format(row.sla) : '—' }}
              </span>
            </td>
            <td class="whitespace-nowrap tabular-nums" role="cell">
              <div class="health-label whitespace-normal text-gray-500 dark:text-gray-400">{{ t('admin.ops.groupHealth.slaTraffic') }}</div>
              <span class="font-semibold" :class="row.error_count_sla > 0 && 'text-red-600 dark:text-red-400'">
                {{ integerFormat.format(row.error_count_sla) }}
              </span>
              <span class="text-gray-500 dark:text-gray-400"> / {{ integerFormat.format(row.request_count_sla) }}</span>
            </td>
            <td class="whitespace-nowrap tabular-nums" role="cell">
              <div class="health-label whitespace-normal text-gray-500 dark:text-gray-400" :title="t('admin.ops.groupHealth.impactHint')">{{ t('admin.ops.groupHealth.impact') }}</div>
              <span
                class="font-bold"
                :class="row.sla_drag > 0 ? 'text-red-600 dark:text-red-400' : row.sla_drag < 0 ? 'text-green-600 dark:text-green-400' : ''"
              >
                {{ t('admin.ops.groupHealth.percentagePoints', { value: impactFormat.format(row.sla_drag * 100) }) }}
              </span>
              <div class="text-gray-500 dark:text-gray-400">
                {{ t('admin.ops.groupHealth.errorShare', { share: percentFormat.format(row.error_share) }) }}
              </div>
            </td>
            <td class="whitespace-nowrap tabular-nums" role="cell">
              <div class="health-label text-gray-500 dark:text-gray-400">{{ t('admin.ops.groupHealth.upstream') }}</div>
              <div class="mt-0.5 grid w-fit grid-cols-3 gap-x-2 text-left leading-tight">
                <span class="text-gray-500 dark:text-gray-400" :title="t('admin.ops.upstreamExcl429529')">{{ t('admin.ops.groupHealth.upstreamOther') }}</span>
                <span class="text-gray-500 dark:text-gray-400">429</span>
                <span class="text-gray-500 dark:text-gray-400">529</span>
                <span class="font-semibold">{{ integerFormat.format(row.upstream_error_count_excl_429_529) }}</span>
                <span class="font-semibold">{{ integerFormat.format(row.upstream_429_count) }}</span>
                <span class="font-semibold">{{ integerFormat.format(row.upstream_529_count) }}</span>
              </div>
            </td>
            <td class="health-actions col-span-2 sm:col-span-4" role="cell">
              <button
                data-testid="health-errors"
                class="btn btn-secondary btn-sm whitespace-nowrap"
                type="button"
                @click="emit('errors', row)"
              >
                {{ t('admin.ops.groupHealth.errorDetails') }}
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>

<style scoped>
.health-card {
  container-type: inline-size;
}

@container (min-width: 49rem) {
  .health-columns {
    display: table-header-group;
    position: sticky;
    top: 0;
    z-index: 1;
  }

  .health-row {
    display: table-row;
  }

  .health-row > th,
  .health-row > td {
    padding: 0.75rem;
  }

  .health-name {
    width: 25%;
  }

  .health-label {
    display: none;
  }

  .health-actions {
    text-align: right;
  }
}
</style>
