<template>
  <BaseDialog
    :show="open"
    :title="t('admin.coupons.records.title', { name: template?.name ?? '' })"
    width="full"
    placement="right"
    @close="emit('close')"
  >
    <div class="space-y-4">
      <div class="flex flex-wrap gap-1" role="group" :aria-label="t('admin.coupons.records.section')">
        <button
          v-for="tab in tabs"
          :key="tab"
          type="button"
          class="btn btn-sm"
          :class="activeTab === tab ? 'btn-primary' : 'btn-secondary'"
          :aria-pressed="activeTab === tab"
          @click="selectTab(tab)"
        >
          {{ t(`admin.coupons.records.${tab}`) }}
        </button>
      </div>

      <form v-if="activeTab === 'grants'" class="grid gap-2 sm:grid-cols-2 lg:grid-cols-[1fr_2fr_1fr_auto]" @submit.prevent="applyFilters">
        <Select
          v-model="filters.status"
          :options="statusOptions"
          :aria-label="t('admin.coupons.records.status')"
          @change="applyFilters"
        />
        <input
          v-model="filters.keyword"
          type="search"
          class="input min-w-0"
          :placeholder="t('admin.coupons.records.keyword')"
          :aria-label="t('admin.coupons.records.keyword')"
        />
        <input
          v-model="filters.batchId"
          type="text"
          inputmode="numeric"
          pattern="[1-9][0-9]*"
          class="input min-w-0"
          :placeholder="t('admin.coupons.records.batchId')"
          :aria-label="t('admin.coupons.records.batchId')"
        />
        <button type="submit" class="btn btn-secondary gap-1.5">
          <Icon name="search" size="sm" />
          {{ t('common.search') }}
        </button>
      </form>

      <div v-if="loadError" class="rounded-xl border border-gray-200 p-5 text-sm dark:border-dark-700" role="alert">
        <p class="flex items-center gap-2 font-medium text-gray-900 dark:text-gray-100">
          <Icon :name="forbidden ? 'lock' : 'exclamationCircle'" size="sm" />
          {{ loadError }}
        </p>
        <button v-if="!forbidden" type="button" class="btn btn-sm btn-secondary mt-3" @click="loadRecords()">
          {{ t('common.tryAgain') }}
        </button>
      </div>

      <DataTable v-else-if="activeTab === 'batches'" :columns="batchColumns" :data="batches" :loading="loading" row-key="id">
        <template #cell-id="{ row }">
          <p class="font-mono font-medium">#{{ row.id }}</p>
          <p class="text-xs text-gray-500 dark:text-gray-400">{{ formatDateTime(row.created_at) }}</p>
        </template>
        <template #cell-target_type="{ row }">
          {{ t(`admin.coupons.records.target.${row.target_type}`) }}
        </template>
        <template #cell-notes="{ row }">
          <div class="max-w-64 space-y-2 whitespace-pre-wrap break-words text-sm">
            <div v-if="row.grant_note">
              <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.coupons.records.grantNote') }}</p>
              <p>{{ row.grant_note }}</p>
            </div>
            <div v-if="row.remark">
              <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.coupons.records.remark') }}</p>
              <p>{{ row.remark }}</p>
            </div>
            <span v-if="!row.grant_note && !row.remark">—</span>
          </div>
        </template>
        <template #cell-counts="{ row }">
          <div class="space-y-0.5 whitespace-nowrap text-xs tabular-nums">
            <p>{{ t('admin.coupons.records.issuedCount', { count: row.issued_count }) }}</p>
            <p class="text-gray-500 dark:text-gray-400">{{ t('admin.coupons.records.skippedCount', { count: row.skipped_count }) }}</p>
            <p class="text-gray-500 dark:text-gray-400">{{ t('admin.coupons.records.revokedCount', { count: row.revoked_count }) }}</p>
          </div>
        </template>
        <template #cell-actions="{ row }">
          <div class="flex flex-wrap items-center gap-2">
            <button type="button" class="btn btn-sm btn-secondary" @click="viewBatch(row.id)">
              {{ t('admin.coupons.records.viewGrants') }}
            </button>
            <button
              v-if="batchAvailability[row.id] === true"
              type="button"
              class="btn btn-sm btn-danger"
              :data-testid="`coupon-revoke-batch-${row.id}`"
              @click="openRevoke({ kind: 'batch', id: row.id })"
            >
              {{ t('admin.coupons.records.revokeBatch') }}
            </button>
            <button
              v-else-if="batchAvailability[row.id] === null"
              type="button"
              class="btn btn-sm btn-secondary"
              @click="checkBatchAvailability(row)"
            >
              {{ t('admin.coupons.records.retryAvailability') }}
            </button>
          </div>
        </template>
        <template #empty>
          <p class="p-8 text-center text-sm text-gray-500 dark:text-gray-400">{{ t('admin.coupons.records.emptyBatches') }}</p>
        </template>
      </DataTable>

      <DataTable v-else :columns="grantColumns" :data="grants" :loading="loading" row-key="id">
        <template #cell-user_email="{ row }">
          <p class="break-all font-medium">{{ row.user_email || '—' }}</p>
          <p class="font-mono text-xs text-gray-500 dark:text-gray-400">#{{ row.user_id }}</p>
        </template>
        <template #cell-status="{ row }">
          <span class="badge" :class="statusClass[row.status as CouponGrantStatus]">
            {{ t(`admin.coupons.records.grantStatus.${row.status}`) }}
          </span>
          <p v-if="row.revoke_reason" class="mt-1 max-w-40 break-words text-xs text-gray-500 dark:text-gray-400">{{ row.revoke_reason }}</p>
        </template>
        <template #cell-grant_note="{ row }">
          <p class="max-w-56 whitespace-pre-wrap break-words">{{ row.grant_note || '—' }}</p>
        </template>
        <template #cell-notified_at="{ row }">
          <span :class="row.notified_at ? 'badge badge-success' : 'badge badge-gray'">
            {{ t(row.notified_at ? 'admin.coupons.records.notified' : 'admin.coupons.records.notNotified') }}
          </span>
          <p v-if="row.notified_at" class="mt-1 whitespace-nowrap text-xs text-gray-500 dark:text-gray-400">{{ formatDateTime(row.notified_at) }}</p>
        </template>
        <template #cell-order="{ row }">
          <p class="break-all font-mono text-xs">{{ row.used_out_trade_no || orderReference(row) }}</p>
          <p v-if="row.used_currency" class="mt-1 whitespace-nowrap text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.coupons.records.orderDiscount', { amount: formatCurrency(row.discount_amount, row.used_currency) }) }}
          </p>
        </template>
        <template #cell-actions="{ row }">
          <button
            v-if="row.status === 'available'"
            type="button"
            class="btn btn-sm btn-danger"
            @click="openRevoke({ kind: 'grant', id: row.id })"
          >
            {{ t('admin.coupons.records.revokeGrant') }}
          </button>
        </template>
        <template #empty>
          <p class="p-8 text-center text-sm text-gray-500 dark:text-gray-400">{{ t('admin.coupons.records.emptyGrants') }}</p>
        </template>
      </DataTable>

      <Pagination
        v-if="total > pageSize"
        :page="page"
        :page-size="pageSize"
        :total="total"
        :show-page-size-selector="false"
        @update:page="loadRecords"
      />
    </div>
  </BaseDialog>

  <BaseDialog
    :show="open && revokeTarget !== null"
    :title="t(revokeTarget?.kind === 'batch' ? 'admin.coupons.records.revokeBatch' : 'admin.coupons.records.revokeGrant')"
    width="narrow"
    :z-index="60"
    :close-on-escape="!revoking"
    :show-close-button="!revoking"
    @close="closeRevoke"
  >
    <form :id="revokeFormId" class="space-y-3" @submit.prevent="confirmRevoke">
      <p class="text-sm text-gray-600 dark:text-gray-300">
        {{ t(revokeTarget?.kind === 'batch' ? 'admin.coupons.records.confirmBatch' : 'admin.coupons.records.confirmGrant', { id: revokeTarget?.id }) }}
      </p>
      <label class="block">
        <span class="input-label">{{ t('admin.coupons.records.reason') }}</span>
        <textarea v-model="revokeReason" class="input resize-y" rows="3" required :disabled="revoking" data-testid="coupon-revoke-reason" />
      </label>
      <p v-if="revokeError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ revokeError }}</p>
    </form>
    <template #footer>
      <div class="flex flex-wrap justify-end gap-2">
        <button type="button" class="btn btn-secondary" :disabled="revoking" @click="closeRevoke">{{ t('common.cancel') }}</button>
        <button
          type="submit"
          :form="revokeFormId"
          class="btn btn-danger"
          :disabled="revoking || !revokeReason.trim()"
          data-testid="coupon-confirm-revoke"
        >
          {{ t(revoking ? 'common.submitting' : 'admin.coupons.records.confirmRevoke') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminCouponsAPI, type AdminCouponTemplate, type CouponGrant, type CouponGrantFilter, type CouponGrantStatus, type CouponIssueBatch } from '@/api/admin/coupons'
import BaseDialog from '@/components/common/BaseDialog.vue'
import DataTable from '@/components/common/DataTable.vue'
import Pagination from '@/components/common/Pagination.vue'
import Select from '@/components/common/Select.vue'
import type { Column } from '@/components/common/types'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { extractApiErrorCode } from '@/utils/apiError'
import { formatCurrency, formatDateTime } from '@/utils/format'

const props = defineProps<{ open: boolean; template: AdminCouponTemplate | null }>()
const emit = defineEmits<{ close: []; changed: [] }>()
const { t } = useI18n()
const appStore = useAppStore()

const tabs = ['batches', 'grants'] as const
type RecordsTab = typeof tabs[number]
type RevokeTarget = { kind: 'batch' | 'grant'; id: number }

const activeTab = ref<RecordsTab>('batches')
const batches = ref<CouponIssueBatch[]>([])
const grants = ref<CouponGrant[]>([])
const batchAvailability = ref<Partial<Record<number, boolean | null>>>({})
const filters = reactive({ status: '' as CouponGrantStatus | '', keyword: '', batchId: '' })
let appliedFilters: CouponGrantFilter = {}
const pageSize = 10
const page = ref(1)
const total = ref(0)
const loading = ref(false)
const forbidden = ref(false)
const loadError = ref('')
let requestVersion = 0

const revokeFormId = `coupon-revoke-${useId()}`
const revokeTarget = ref<RevokeTarget | null>(null)
const revokeReason = ref('')
const revokeError = ref('')
const revoking = ref(false)

const statusClass: Record<CouponGrantStatus, string> = {
  available: 'badge-success',
  locked: 'badge-warning',
  used: 'badge-primary',
  expired: 'badge-gray',
  revoked: 'badge-danger'
}
const statusOptions = computed(() => [
  { value: '', label: t('common.all') },
  ...Object.keys(statusClass).map(value => ({ value, label: t(`admin.coupons.records.grantStatus.${value}`) }))
])

const batchColumns = computed<Column[]>(() => [
  { key: 'id', label: t('admin.coupons.records.batch') },
  { key: 'target_type', label: t('admin.coupons.records.targetType') },
  { key: 'notes', label: t('admin.coupons.records.notes') },
  { key: 'counts', label: t('admin.coupons.records.counts') },
  { key: 'actions', label: t('common.actions') }
])
const grantColumns = computed<Column[]>(() => [
  { key: 'user_email', label: t('admin.coupons.records.user') },
  { key: 'status', label: t('admin.coupons.records.status') },
  { key: 'grant_note', label: t('admin.coupons.records.grantNote') },
  { key: 'notified_at', label: t('admin.coupons.records.notification') },
  { key: 'order', label: t('admin.coupons.records.order') },
  { key: 'actions', label: t('common.actions') }
])

function isForbidden(err: unknown) {
  return (err as { status?: number } | null)?.status === 403
}

function orderReference(row: CouponGrant) {
  const orderId = row.used_order_id ?? row.locked_order_id
  return orderId ? `#${orderId}` : '—'
}

async function checkBatchAvailability(batch: CouponIssueBatch) {
  const templateId = props.template?.id
  if (!templateId || batch.issued_count <= batch.revoked_count) return
  const version = requestVersion
  delete batchAvailability.value[batch.id]
  // Individual revocations, redemptions and expiry are absent from the batch totals.
  try {
    const { data: result } = await adminCouponsAPI.listGrants(templateId, { page: 1, page_size: 1, status: 'available', batch_id: batch.id })
    if (version === requestVersion) batchAvailability.value[batch.id] = result.total > 0
  } catch {
    if (version === requestVersion) batchAvailability.value[batch.id] = null
  }
}

async function loadRecords(nextPage = page.value) {
  const templateId = props.template?.id
  if (!props.open || !templateId) return
  const version = ++requestVersion
  const tab = activeTab.value
  page.value = nextPage
  total.value = 0
  loadError.value = ''
  forbidden.value = false
  loading.value = true
  batchAvailability.value = {}
  const pagination = { page: nextPage, page_size: pageSize }
  try {
    if (tab === 'batches') {
      const { data: result } = await adminCouponsAPI.listBatches(templateId, pagination)
      if (version !== requestVersion) return
      batches.value = result.items ?? []
      total.value = result.total
      batches.value.forEach(batch => void checkBatchAvailability(batch))
    } else {
      const { data: result } = await adminCouponsAPI.listGrants(templateId, { ...pagination, ...appliedFilters })
      if (version !== requestVersion) return
      const lastPage = Math.max(1, Math.ceil(result.total / pageSize))
      if (nextPage > lastPage) {
        await loadRecords(lastPage)
        return
      }
      grants.value = result.items ?? []
      total.value = result.total
    }
  } catch (err: unknown) {
    if (version !== requestVersion) return
    forbidden.value = isForbidden(err)
    loadError.value = t(forbidden.value ? 'admin.coupons.records.forbidden' : 'admin.coupons.records.loadError')
  } finally {
    if (version === requestVersion) loading.value = false
  }
}

function selectTab(tab: RecordsTab) {
  if (tab === activeTab.value) return
  activeTab.value = tab
  void loadRecords(1)
}

function applyFilters() {
  const batchId = Number(filters.batchId)
  if (filters.batchId && (!Number.isSafeInteger(batchId) || batchId <= 0)) return
  appliedFilters = {
    status: filters.status || undefined,
    keyword: filters.keyword.trim() || undefined,
    batch_id: batchId || undefined
  }
  void loadRecords(1)
}

function viewBatch(batchId: number) {
  filters.status = ''
  filters.keyword = ''
  filters.batchId = String(batchId)
  activeTab.value = 'grants'
  applyFilters()
}

function openRevoke(target: RevokeTarget) {
  revokeTarget.value = target
  revokeReason.value = ''
  revokeError.value = ''
}

function closeRevoke() {
  if (!revoking.value) revokeTarget.value = null
}

async function confirmRevoke() {
  const target = revokeTarget.value
  const reason = revokeReason.value.trim()
  if (!target || !reason || revoking.value) return
  revoking.value = true
  revokeError.value = ''
  try {
    if (target.kind === 'batch') {
      const { data: batch } = await adminCouponsAPI.revokeBatch(target.id, { reason })
      appStore.showSuccess(t('admin.coupons.records.batchRevoked', { count: batch.revoked_count }))
    } else {
      await adminCouponsAPI.revokeGrant(target.id, { reason })
      appStore.showSuccess(t('admin.coupons.records.grantRevoked'))
    }
    revokeTarget.value = null
    emit('changed')
    void loadRecords()
  } catch (err: unknown) {
    if (isForbidden(err)) revokeError.value = t('admin.coupons.records.forbidden')
    else if (extractApiErrorCode(err) === 'COUPON_UNAVAILABLE') revokeError.value = t('admin.coupons.records.grantUnavailable')
    else revokeError.value = t('admin.coupons.records.revokeError')
  } finally {
    revoking.value = false
  }
}

watch([() => props.open, () => props.template?.id], ([open, id]) => {
  requestVersion++
  if (!open || !id) return
  activeTab.value = 'batches'
  filters.status = ''
  filters.keyword = ''
  filters.batchId = ''
  appliedFilters = {}
  revokeTarget.value = null
  void loadRecords(1)
}, { immediate: true })

onBeforeUnmount(() => { requestVersion++ })
</script>
