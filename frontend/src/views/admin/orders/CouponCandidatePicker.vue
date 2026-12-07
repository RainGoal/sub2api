<template>
  <div class="space-y-3">
    <div class="grid grid-cols-2 gap-x-2 gap-y-2 sm:grid-cols-3 xl:grid-cols-5">
      <label class="col-span-2 block sm:col-span-1">
        <span class="input-label">{{ t('admin.coupons.issue.picker.keyword') }}</span>
        <input v-model="filters.keyword" type="search" class="input w-full" :placeholder="t('admin.coupons.issue.picker.keywordPlaceholder')" />
      </label>
      <label class="block">
        <span class="input-label">{{ t('admin.coupons.issue.picker.role') }}</span>
        <select v-model="filters.role" class="input w-full">
          <option value="">{{ t('admin.coupons.issue.picker.anyRole') }}</option>
          <option value="user">{{ t('admin.coupons.issue.picker.user') }}</option>
          <option value="admin">{{ t('admin.coupons.issue.picker.admin') }}</option>
        </select>
      </label>
      <label class="block">
        <span class="input-label">{{ t('admin.coupons.issue.picker.subscription') }}</span>
        <select v-model="filters.subscription_status" class="input w-full">
          <option value="">{{ t('admin.coupons.issue.picker.anySubscription') }}</option>
          <option value="active">{{ t('admin.coupons.issue.picker.hasSubscription') }}</option>
          <option value="none">{{ t('admin.coupons.issue.picker.noSubscription') }}</option>
        </select>
      </label>
      <label class="block">
        <span class="input-label">{{ t('admin.coupons.issue.picker.group') }}</span>
        <select v-model="filters.subscription_group_id" class="input w-full" :disabled="groupLoading || groupError">
          <option :value="0">{{ t('admin.coupons.issue.picker.anyGroup') }}</option>
          <option v-for="group in groups" :key="group.id" :value="group.id">{{ group.name }}</option>
        </select>
      </label>
      <label class="block">
        <span class="input-label">{{ t('admin.coupons.issue.picker.recharge') }}</span>
        <select v-model="filters.recharge" class="input w-full">
          <option value="">{{ t('admin.coupons.issue.picker.anyRecharge') }}</option>
          <option value="yes">{{ t('admin.coupons.issue.picker.hasRecharged') }}</option>
          <option value="no">{{ t('admin.coupons.issue.picker.hasNotRecharged') }}</option>
        </select>
      </label>
      <label class="block">
        <span class="input-label">{{ t('admin.coupons.issue.picker.minRecharged') }}</span>
        <input v-model="filters.min_total_recharged" type="number" min="0" step="any" class="input w-full" />
      </label>
      <label class="block">
        <span class="input-label">{{ t('admin.coupons.issue.picker.minBalance') }}</span>
        <input v-model="filters.min_balance" type="number" min="0" step="any" class="input w-full" />
      </label>
      <label class="block">
        <span class="input-label">{{ t('admin.coupons.issue.picker.active') }}</span>
        <select v-model="filters.active_within_days" class="input w-full">
          <option :value="0">{{ t('admin.coupons.issue.picker.anyActive') }}</option>
          <option v-for="n in [7, 30, 90]" :key="n" :value="n">{{ t('admin.coupons.issue.picker.activeDays', { n }) }}</option>
        </select>
      </label>
      <label class="block min-w-0">
        <span class="input-label">{{ t('admin.coupons.issue.picker.registeredAfter') }}</span>
        <input v-model="filters.registered_after" type="date" class="input min-w-0 w-full" />
      </label>
      <label class="block min-w-0">
        <span class="input-label">{{ t('admin.coupons.issue.picker.registeredBefore') }}</span>
        <input v-model="filters.registered_before" type="date" class="input min-w-0 w-full" />
      </label>
    </div>
    <div class="flex flex-wrap items-center justify-between gap-2">
      <label class="inline-flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
        <input v-model="filters.eligible_only" type="checkbox" class="form-checkbox" />
        {{ t('admin.coupons.issue.picker.eligibleOnly') }}
      </label>
      <button type="button" class="btn btn-ghost btn-sm" @click="Object.assign(filters, defaultFilters())">
        {{ t('admin.coupons.issue.picker.reset') }}
      </button>
    </div>
    <p v-if="groupError" class="text-xs text-amber-800 dark:text-amber-300" role="status">
      {{ t('admin.coupons.issue.picker.groupsError') }}
      <button type="button" class="ml-1 underline" @click="loadGroups">{{ t('common.tryAgain') }}</button>
    </p>

    <div
      v-if="target !== 'all_active_users'"
      class="flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-sm"
      :class="bulk
        ? 'border-primary-200 bg-primary-50 text-primary-900 dark:border-primary-800 dark:bg-primary-900/25 dark:text-primary-200'
        : 'border-gray-200 bg-gray-50 text-gray-700 dark:border-dark-700 dark:bg-dark-900/45 dark:text-gray-300'"
    >
      <span aria-live="polite">{{ t(bulk ? 'admin.coupons.issue.picker.filtered' : 'admin.coupons.issue.picker.selected', { count: bulk ? total : selectedCount }) }}</span>
      <button
        v-if="bulk"
        type="button"
        class="font-medium underline underline-offset-2"
        @click="emit('manual')"
      >
        {{ t('admin.coupons.issue.picker.exitAll') }}
      </button>
      <button
        v-else-if="total > 0 && !loading && !error && !validationError"
        type="button"
        class="font-medium text-primary-700 underline underline-offset-2 dark:text-primary-300"
        @click="emit('selectAll', query)"
      >
        {{ t('admin.coupons.issue.picker.selectAll', { count: total }) }}
      </button>
    </div>

    <div class="overflow-hidden rounded-lg border border-gray-200 dark:border-dark-700" :aria-busy="loading">
      <p v-if="loading" class="px-3 py-8 text-center text-sm text-gray-500 dark:text-gray-400" role="status">{{ t('common.loading') }}</p>
      <p v-else-if="validationError || error" class="px-3 py-6 text-center text-sm text-red-600 dark:text-red-400" role="alert">
        {{ validationError || error }}
        <button v-if="error && !validationError" type="button" class="ml-1 underline" @click="reload++">{{ t('common.tryAgain') }}</button>
      </p>
      <p v-else-if="!items.length" class="px-3 py-8 text-center text-sm text-gray-500 dark:text-gray-400" role="status">
        {{ t('admin.coupons.issue.picker.noCandidates') }}
      </p>
      <template v-else>
        <div class="max-h-72 overflow-auto">
          <table class="w-full min-w-[41rem] text-left text-xs">
            <thead class="sticky top-0 z-10 bg-gray-50 text-gray-600 dark:bg-dark-800 dark:text-gray-300">
              <tr>
                <th scope="col" class="px-3 py-2">
                  <input
                    v-if="!bulk"
                    type="checkbox"
                    class="form-checkbox"
                    :aria-label="t('admin.coupons.issue.picker.selectPage')"
                    :checked="eligibleRows.length > 0 && selectedOnPage === eligibleRows.length"
                    :indeterminate.prop="selectedOnPage > 0 && selectedOnPage < eligibleRows.length"
                    :disabled="!eligibleRows.length"
                    @change="emit('togglePage', eligibleRows, ($event.target as HTMLInputElement).checked)"
                  />
                </th>
                <th scope="col" class="px-2 py-2 font-medium">{{ t('admin.coupons.issue.picker.email') }}</th>
                <th scope="col" class="px-2 py-2 font-medium">{{ t('admin.coupons.issue.picker.finance') }}</th>
                <th scope="col" class="px-2 py-2 font-medium">{{ t('admin.coupons.issue.picker.group') }}</th>
                <th scope="col" class="px-2 py-2 font-medium">{{ t('admin.coupons.issue.picker.dates') }}</th>
                <th scope="col" class="px-2 py-2 font-medium">{{ t('admin.coupons.issue.picker.holdings') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr v-for="user in items" :key="user.id" :class="bulk && isExcluded(user) ? 'bg-amber-50/70 dark:bg-amber-900/15' : ''">
                <td class="px-3 py-2">
                  <input
                    type="checkbox"
                    class="form-checkbox"
                    :aria-label="t('admin.coupons.issue.picker.selectUser', { email: user.email })"
                    :checked="user.eligible && (bulk ? !isExcluded(user) : isSelected(user))"
                    :disabled="!user.eligible"
                    @change="emit('toggleUser', user, ($event.target as HTMLInputElement).checked)"
                  />
                </td>
                <td class="max-w-52 break-all px-2 py-2 text-gray-900 dark:text-gray-100">
                  <span class="font-medium">{{ user.email }}</span>
                  <div class="mt-0.5 flex flex-wrap items-center gap-x-1.5 text-gray-500 dark:text-gray-400">
                    <span class="tabular-nums">#{{ user.id }}</span>
                    <span v-if="user.username">{{ user.username }}</span>
                    <span v-if="user.role === 'admin'" class="badge badge-primary">{{ t('admin.coupons.issue.picker.admin') }}</span>
                  </div>
                </td>
                <td class="whitespace-nowrap px-2 py-2 tabular-nums">
                  <p>{{ amount.format(user.balance) }}</p>
                  <p class="text-gray-500 dark:text-gray-400">{{ amount.format(user.total_recharged) }}</p>
                </td>
                <td class="max-w-36 break-words px-2 py-2">
                  {{ user.active_subscription_groups?.join(' · ') || '—' }}
                </td>
                <td class="whitespace-nowrap px-2 py-2 tabular-nums">
                  <p>{{ formatDateTimeToMinute(user.last_active_at, locale) || '—' }}</p>
                  <p class="text-gray-500 dark:text-gray-400">{{ formatDateTimeToMinute(user.created_at, locale) || '—' }}</p>
                </td>
                <td class="whitespace-nowrap px-2 py-2">
                  <span class="badge tabular-nums" :class="user.eligible ? 'badge-success' : 'badge-gray'">
                    {{ user.holdings }}/{{ user.max_per_user }} {{ t(user.eligible ? 'admin.coupons.issue.picker.available' : 'admin.coupons.issue.picker.limit') }}
                  </span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <Pagination v-if="total > pageSize" v-model:page="page" :page-size="pageSize" :total="total" :show-page-size-selector="false" />
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminCouponsAPI, type CouponIssueCandidate, type CouponIssueTarget, type CouponIssueUserFilter } from '@/api/admin/coupons'
import { getAllIncludingInactive } from '@/api/admin/groups'
import Pagination from '@/components/common/Pagination.vue'
import type { AdminGroup } from '@/types'
import { formatDateTimeToMinute } from '@/utils/format'
import { couponErrorMessage } from './couponDisplay'

const props = defineProps<{
  templateId: number
  target: CouponIssueTarget
  bulk: boolean
  selectedCount: number
  isSelected: (user: CouponIssueCandidate) => boolean
  isExcluded: (user: CouponIssueCandidate) => boolean
}>()

const emit = defineEmits<{
  filterChanged: []
  selectAll: [filter: CouponIssueUserFilter]
  manual: []
  togglePage: [users: CouponIssueCandidate[], selected: boolean]
  toggleUser: [user: CouponIssueCandidate, selected: boolean]
}>()

const { t, locale } = useI18n()
const pageSize = 20
const page = ref(1)
const total = ref(0)
const items = ref<CouponIssueCandidate[]>([])
const loading = ref(true)
const error = ref('')
const reload = ref(0)
const groups = ref<AdminGroup[]>([])
const groupLoading = ref(false)
const groupError = ref(false)
let disposed = false

function defaultFilters() {
  return {
    keyword: '',
    role: '' as CouponIssueUserFilter['role'] | '',
    subscription_status: '' as CouponIssueUserFilter['subscription_status'] | '',
    subscription_group_id: 0,
    recharge: '',
    min_total_recharged: '' as number | '',
    min_balance: '' as number | '',
    active_within_days: 0,
    registered_after: '',
    registered_before: '',
    eligible_only: true,
  }
}

const filters = reactive(defaultFilters())
function dateBoundary(day: string, end = false) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(day)) return undefined
  const date = new Date(day + (end ? 'T23:59:59.999' : 'T00:00:00'))
  if (!Number.isFinite(date.getTime())) return undefined
  const iso = date.toISOString()
  return end ? iso.replace('.999Z', '.999999Z') : iso
}

const validationError = computed(() => {
  if ((filters.registered_after && !dateBoundary(filters.registered_after)) ||
      (filters.registered_before && !dateBoundary(filters.registered_before, true)) ||
      (filters.registered_after && filters.registered_before && filters.registered_after > filters.registered_before)) {
    return t('admin.coupons.issue.picker.invalidDates')
  }
  if ([filters.min_total_recharged, filters.min_balance].some(value => value !== '' && (!Number.isFinite(value) || value < 0))) {
    return t('admin.coupons.issue.picker.invalidAmounts')
  }
  return ''
})
const query = computed<CouponIssueUserFilter>(() => ({
  keyword: filters.keyword.trim() || undefined,
  role: filters.role || undefined,
  subscription_status: filters.subscription_status || undefined,
  subscription_group_id: filters.subscription_group_id || undefined,
  has_recharged: filters.recharge ? filters.recharge === 'yes' : undefined,
  min_total_recharged: filters.min_total_recharged === '' ? undefined : filters.min_total_recharged,
  min_balance: filters.min_balance === '' ? undefined : filters.min_balance,
  active_within_days: filters.active_within_days || undefined,
  registered_after: dateBoundary(filters.registered_after),
  registered_before: dateBoundary(filters.registered_before, true),
  eligible_only: filters.eligible_only,
}))

const eligibleRows = computed(() => items.value.filter(user => user.eligible))
const selectedOnPage = computed(() => eligibleRows.value.filter(props.isSelected).length)
const amount = computed(() => new Intl.NumberFormat(locale.value, { maximumFractionDigits: 4 }))

watch(query, () => {
  page.value = 1
  total.value = 0
  emit('filterChanged')
}, { flush: 'sync' })

watch([query, page, reload], ([filter, currentPage], previous, onCleanup) => {
  items.value = []
  error.value = ''
  loading.value = !validationError.value
  if (!loading.value) return

  const controller = new AbortController()
  const delay = previous?.[0] && filter.keyword !== previous[0].keyword ? 250 : 0
  const timer = setTimeout(async () => {
    try {
      const { data } = await adminCouponsAPI.listIssueCandidates(props.templateId, {
        ...filter, page: currentPage, page_size: pageSize,
      }, controller.signal)
      if (controller.signal.aborted) return
      if (currentPage > data.pages) {
        page.value = Math.max(data.pages, 1)
        if (page.value !== currentPage) return
      }
      items.value = data.items
      total.value = data.total
    } catch (err) {
      if (!controller.signal.aborted) {
        total.value = 0
        error.value = couponErrorMessage(err, t, t('admin.coupons.issue.picker.candidatesError'))
      }
    } finally {
      if (!controller.signal.aborted) loading.value = false
    }
  }, delay)
  onCleanup(() => {
    clearTimeout(timer)
    controller.abort()
  })
}, { immediate: true })

async function loadGroups() {
  groupLoading.value = true
  groupError.value = false
  try {
    const all = await getAllIncludingInactive()
    if (!disposed) groups.value = all.filter(group => group.subscription_type === 'subscription')
  } catch {
    if (!disposed) groupError.value = true
  } finally {
    if (!disposed) groupLoading.value = false
  }
}

onMounted(loadGroups)
onBeforeUnmount(() => { disposed = true })
</script>
