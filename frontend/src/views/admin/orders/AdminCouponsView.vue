<template>
  <AppLayout>
    <TablePageLayout>
      <template #filters>
        <div v-if="!loadError" class="mb-3 grid grid-cols-2 gap-2 sm:gap-3 lg:grid-cols-5">
          <section v-for="metric in metrics" :key="metric.key" class="card min-w-0 p-3 sm:p-4">
            <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ metric.label }}</p>
            <p class="mt-1.5 text-xl font-semibold tabular-nums text-gray-900 dark:text-white">
              {{ summary ? formatNumber(summary[metric.key]) : '—' }}
            </p>
          </section>
          <section class="card col-span-2 min-w-0 p-3 sm:p-4 lg:col-span-1">
            <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.coupons.metrics.discount') }}</p>
            <div v-if="discountTotals.length" class="mt-1.5 flex flex-wrap gap-x-3 gap-y-1">
              <p v-for="[currency, amount] in discountTotals" :key="currency" class="whitespace-nowrap font-semibold tabular-nums text-emerald-700 dark:text-emerald-300">
                <span class="mr-1 text-xs">{{ currency }}</span>{{ money(amount, currency) }}
              </p>
            </div>
            <p v-else class="mt-1.5 text-xl font-semibold text-gray-900 dark:text-white">{{ summary ? '0' : '—' }}</p>
          </section>
        </div>

        <form class="card flex flex-wrap items-center gap-2 p-3 sm:p-4" @submit.prevent="applyFilters">
          <button type="button" class="btn btn-primary order-first w-full gap-1.5 sm:order-last sm:w-auto" :disabled="forbidden || loading || templateLoading" @click="openCreate">
            <Icon name="plus" size="sm" />{{ t('admin.coupons.create') }}
          </button>
          <Select v-model="filters.status" :options="statusOptions" class="w-full sm:w-36" :aria-label="t('common.status')" @change="applyFilters" />
          <Select v-model="filters.scope" :options="scopeOptions" class="w-full sm:w-40" :aria-label="t('admin.coupons.columns.scope')" @change="applyFilters" />
          <input v-model.trim="filters.keyword" type="search" class="input min-w-[9rem] flex-1" :placeholder="t('admin.coupons.searchPlaceholder')" :aria-label="t('admin.coupons.searchPlaceholder')" @search="applyFilters" />
          <button type="submit" class="btn btn-secondary">{{ t('common.search') }}</button>
          <button type="button" class="btn btn-secondary" :disabled="loading || forbidden" :aria-label="t('common.refresh')" @click="load()">
            <Icon name="refresh" size="md" />
          </button>
        </form>
      </template>

      <template #table>
        <DataTable :columns="columns" :data="items" :loading="loading" row-key="id">
          <template #cell-name="{ row }">
            <span class="block max-w-56 break-words font-medium text-gray-900 dark:text-white">{{ row.name }}</span>
            <code class="block max-w-56 break-all text-xs text-gray-500 dark:text-gray-400">{{ row.code }}</code>
          </template>
          <template #cell-scope="{ row }">
            <span class="badge badge-primary">{{ t(`admin.coupons.scope.${row.scope}`) }}</span>
            <div v-if="row.scope === 'subscription'" class="mt-1 flex max-w-56 flex-wrap gap-1">
              <span v-for="plan in (row.plan_names.length ? row.plan_names : row.plan_ids?.map((id: number) => `#${id}`))" :key="plan" class="badge badge-gray max-w-full whitespace-normal break-all">{{ plan }}</span>
              <span v-if="!row.plan_ids?.length" class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.coupons.allPlans') }}</span>
            </div>
          </template>
          <template #cell-discount="{ row }">
            <p class="whitespace-nowrap font-semibold tabular-nums text-emerald-700 dark:text-emerald-300">{{ formatCouponDiscount(row, t, locale) }}</p>
            <p v-if="row.max_discount_amount" class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.coupons.cap', { amount: money(row.max_discount_amount, row.currency) }) }}</p>
          </template>
          <template #cell-rules="{ row }">
            <p class="text-sm">{{ row.min_order_amount > 0 ? t('admin.coupons.minimum', { amount: money(row.min_order_amount, row.currency) }) : t('admin.coupons.noMinimum') }}</p>
            <div class="mt-1 flex min-w-28 flex-wrap gap-1">
              <span class="badge" :class="row.stack_with_recharge_bonus ? 'badge-success' : 'badge-gray'">{{ t(row.stack_with_recharge_bonus ? 'admin.coupons.bonusOn' : 'admin.coupons.bonusOff') }}</span>
              <span class="badge" :class="row.stack_with_invoice ? 'badge-success' : 'badge-gray'">{{ t(row.stack_with_invoice ? 'admin.coupons.invoiceOn' : 'admin.coupons.invoiceOff') }}</span>
            </div>
          </template>
          <template #cell-validity="{ row }">
            <p v-if="row.validity_type === 'relative_days'" class="whitespace-nowrap text-sm">{{ t('admin.coupons.relativeDays', { count: row.valid_days }) }}</p>
            <div v-else class="whitespace-nowrap text-xs text-gray-600 dark:text-gray-300">
              <p v-if="row.valid_from">{{ t('admin.coupons.validFrom', { date: formatDateTime(row.valid_from) }) }}</p>
              <p v-if="row.valid_until">{{ t('admin.coupons.validUntil', { date: formatDateTime(row.valid_until) }) }}</p>
              <p v-if="!row.valid_from && !row.valid_until">{{ t('admin.coupons.alwaysValid') }}</p>
            </div>
          </template>
          <template #cell-counts="{ row }">
            <dl class="grid grid-cols-[1fr_auto] gap-x-2 whitespace-nowrap text-xs tabular-nums">
              <dt>{{ t('admin.coupons.counts.issued') }}</dt><dd class="text-right font-medium">{{ formatNumber(row.issued_count) }}</dd>
              <dt>{{ t('admin.coupons.counts.available') }}</dt><dd class="text-right font-medium">{{ formatNumber(row.available_count) }}</dd>
              <dt>{{ t('admin.coupons.counts.used') }}</dt><dd class="text-right font-medium">{{ formatNumber(row.used_count) }}</dd>
            </dl>
          </template>
          <template #cell-status="{ row }">
            <div class="flex items-center gap-2 whitespace-nowrap">
              <Toggle
                :model-value="row.status === 'active'"
                :disabled="updatingStatuses.has(row.id)"
                :aria-label="t('admin.coupons.toggleStatus', { name: row.name })"
                class="disabled:opacity-60"
                @update:model-value="changeStatus(row, $event)"
              />
              <span class="text-xs" :class="row.status === 'active' ? 'text-emerald-700 dark:text-emerald-300' : 'text-gray-500 dark:text-gray-400'">
                {{ t(`admin.coupons.status.${row.status}`) }}
              </span>
            </div>
          </template>
          <template #cell-actions="{ row }">
            <div class="flex min-w-32 flex-wrap gap-1.5">
              <button type="button" class="btn btn-primary btn-sm" :disabled="row.status !== 'active' || updatingStatuses.has(row.id) || templateLoading" @click="openDialog('issue', row)">{{ t('admin.coupons.issueAction') }}</button>
              <button type="button" class="btn btn-secondary btn-sm" :disabled="templateLoading || updatingStatuses.has(row.id)" @click="openTemplateDialog('template', row.id)">{{ t('common.edit') }}</button>
              <button type="button" class="btn btn-secondary btn-sm" :disabled="templateLoading" @click="openDialog('records', row)">{{ t('admin.coupons.recordsAction') }}</button>
              <button type="button" class="btn btn-danger btn-sm" :disabled="templateLoading || updatingStatuses.has(row.id)" @click="openTemplateDialog('delete', row.id)">{{ t('common.delete') }}</button>
            </div>
          </template>
          <template #empty>
            <div class="flex flex-col items-center gap-2 py-4 text-center">
              <Icon :name="forbidden ? 'lock' : loadError ? 'exclamationCircle' : 'inbox'" size="xl" class="text-gray-400" />
              <p class="font-medium text-gray-900 dark:text-white">{{ loadError || t('admin.coupons.empty') }}</p>
              <button v-if="loadError && !forbidden" type="button" class="btn btn-secondary btn-sm" @click="load()">{{ t('common.tryAgain') }}</button>
            </div>
          </template>
        </DataTable>
      </template>

      <template #pagination>
        <Pagination v-if="total > 0" :page="page" :page-size="pageSize" :total="total" :show-page-size-selector="showPageSizeSelector" @update:page="changePage" @update:page-size="changePageSize" />
      </template>
    </TablePageLayout>

    <CouponTemplateDialog :open="dialog === 'template'" :template="selected" @close="closeDialog" @saved="onSaved" />
    <CouponIssueDialog :open="dialog === 'issue'" :template="selected" @close="closeDialog" @issued="load()" />
    <CouponRecordsDrawer :open="dialog === 'records'" :template="selected" @close="closeDialog" @changed="load()" />
    <BaseDialog
      :show="dialog === 'delete'"
      :title="t('admin.coupons.deletion.title')"
      width="narrow"
      :close-on-escape="!deleting"
      :show-close-button="!deleting"
      @close="closeDialog"
    >
      <div v-if="selected" class="space-y-4 text-sm">
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div class="min-w-0">
            <p class="break-words font-medium text-gray-900 dark:text-white">{{ selected.name }}</p>
            <code class="break-all text-xs text-gray-500 dark:text-gray-400">{{ selected.code }}</code>
          </div>
          <span class="badge" :class="selected.status === 'active' ? 'badge-success' : 'badge-gray'">
            {{ t(`admin.coupons.status.${selected.status}`) }}
          </span>
        </div>
        <p class="text-gray-600 dark:text-gray-300">
          {{ t(selected.used_count > 0 || selected.has_order_history ? 'admin.coupons.deletion.soft' : 'admin.coupons.deletion.hard') }}
        </p>
        <p v-if="selected.locked_count > 0" role="alert" class="text-red-700 dark:text-red-300">
          {{ t('admin.coupons.errors.COUPON_TEMPLATE_HAS_LOCKED_COUPONS', { locked_count: formatNumber(selected.locked_count) }) }}
        </p>
        <div v-if="deleteAvailableCount > 0" class="space-y-2">
          <label class="flex items-start gap-2 text-gray-900 dark:text-white">
            <input
              v-model="revokeAvailable"
              type="checkbox"
              class="mt-0.5 h-4 w-4 rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-600 dark:bg-dark-800"
              :disabled="deleting || selected.locked_count > 0"
            />
            {{ t('admin.coupons.deletion.revokeAvailable', { count: formatNumber(deleteAvailableCount) }) }}
          </label>
          <p v-if="!revokeAvailable && selected.locked_count === 0" class="text-gray-600 dark:text-gray-300">
            {{ t('admin.coupons.deletion.requireRevocation') }}
          </p>
          <label v-if="revokeAvailable && selected.locked_count === 0" class="block">
            <span class="input-label">{{ t('admin.coupons.deletion.reason') }}</span>
            <textarea v-model.trim="deleteReason" rows="2" class="input resize-y" :disabled="deleting" />
          </label>
        </div>
        <p v-if="deleteError" role="alert" class="text-red-700 dark:text-red-300">{{ deleteError }}</p>
      </div>
      <template #footer>
        <div class="flex flex-wrap justify-end gap-2">
          <button type="button" class="btn btn-secondary" :disabled="deleting" @click="closeDialog">
            {{ t('common.cancel') }}
          </button>
          <button type="button" class="btn btn-danger" :disabled="!canDelete" @click="confirmDelete">
            {{ t(deleting ? 'common.submitting' : 'admin.coupons.deletion.confirm') }}
          </button>
        </div>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminCouponsAPI, type AdminCouponTemplate, type CouponSummary, type CouponScope, type CouponTemplateStatus } from '@/api/admin/coupons'
import AppLayout from '@/components/layout/AppLayout.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import DataTable from '@/components/common/DataTable.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import type { Column } from '@/components/common/types'
import { formatPaymentAmount } from '@/components/payment/currency'
import { getPersistedPageSize, setPersistedPageSize } from '@/composables/usePersistedPageSize'
import { useAppStore } from '@/stores/app'
import { extractApiErrorCode, extractApiErrorMetadata } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import { getConfiguredTablePageSizeOptions } from '@/utils/tablePreferences'
import CouponTemplateDialog from './CouponTemplateDialog.vue'
import CouponIssueDialog from './CouponIssueDialog.vue'
import CouponRecordsDrawer from './CouponRecordsDrawer.vue'
import { couponErrorMessage, formatCouponDiscount, isCouponForbidden } from './couponDisplay'

const { t, locale } = useI18n()
const appStore = useAppStore()
const filters = reactive<{ status: CouponTemplateStatus | ''; scope: CouponScope | ''; keyword: string }>({ status: '', scope: '', keyword: '' })
const items = ref<AdminCouponTemplate[]>([])
const summary = ref<CouponSummary>()
const page = ref(1)
const maxPageSize = 100
const pageSize = ref(Math.min(getPersistedPageSize(), maxPageSize))
const showPageSizeSelector = getConfiguredTablePageSizeOptions().every(size => size <= maxPageSize)
const total = ref(0)
const loading = ref(true)
const loadError = ref('')
const forbidden = ref(false)
const updatingStatuses = reactive(new Set<number>())
const templateLoading = ref(false)
const dialog = ref<'template' | 'issue' | 'records' | 'delete' | null>(null)
const selected = ref<AdminCouponTemplate | null>(null)
const deleting = ref(false)
const revokeAvailable = ref(false)
const deleteReason = ref('')
const deleteError = ref('')
const deleteAvailableCount = computed(() => selected.value?.unexpired_available_count ?? selected.value?.available_count ?? 0)
const canDelete = computed(() => dialog.value === 'delete' && !deleting.value && selected.value?.locked_count === 0
  && (deleteAvailableCount.value === 0 || revokeAvailable.value))
let request: AbortController | undefined
let disposed = false

const metrics = computed(() => [
  { key: 'active_template_count', label: t('admin.coupons.metrics.active') },
  { key: 'issued_count', label: t('admin.coupons.metrics.issued') },
  { key: 'available_count', label: t('admin.coupons.metrics.available') },
  { key: 'used_count', label: t('admin.coupons.metrics.used') }
] as const)
const discountTotals = computed(() => Object.entries(summary.value?.total_discount_by_currency || {}).sort(([a], [b]) => a.localeCompare(b)))
const numberFormat = computed(() => new Intl.NumberFormat(locale.value))
const formatNumber = (value: number) => numberFormat.value.format(value)
const money = (amount: number, currency: string) => formatPaymentAmount(amount, currency, locale.value)

const statusOptions = computed(() => [
  { value: '', label: t('admin.coupons.allStatuses') },
  { value: 'active', label: t('admin.coupons.status.active') },
  { value: 'disabled', label: t('admin.coupons.status.disabled') }
])
const scopes: CouponScope[] = ['subscription', 'balance', 'all']
const scopeOptions = computed(() => [
  { value: '', label: t('admin.coupons.allScopes') },
  ...scopes.map(value => ({ value, label: t(`admin.coupons.scope.${value}`) }))
])
const columns = computed<Column[]>(() => [
  { key: 'name', label: t('admin.coupons.columns.name') },
  { key: 'scope', label: t('admin.coupons.columns.scope') },
  { key: 'discount', label: t('admin.coupons.columns.discount') },
  { key: 'rules', label: t('admin.coupons.columns.rules') },
  { key: 'validity', label: t('admin.coupons.columns.validity') },
  { key: 'counts', label: t('admin.coupons.columns.counts') },
  { key: 'status', label: t('common.status') },
  { key: 'actions', label: t('common.actions') }
])

async function load() {
  if (disposed) return
  request?.abort()
  const current = new AbortController()
  request = current
  loading.value = true
  loadError.value = ''
  try {
    const { data } = await adminCouponsAPI.listTemplates({
      page: page.value,
      page_size: pageSize.value,
      ...filters
    }, current.signal)
    if (current.signal.aborted) return
    if (page.value > data.pages) {
      page.value = data.pages
      await load()
      return
    }
    items.value = data.items
    summary.value = data.summary
    total.value = data.total
    forbidden.value = false
  } catch (err) {
    if (current.signal.aborted) return
    items.value = []
    summary.value = undefined
    total.value = 0
    forbidden.value = isCouponForbidden(err)
    loadError.value = couponErrorMessage(err, t, t('admin.coupons.loadError'))
  } finally {
    if (!current.signal.aborted) loading.value = false
  }
}

function changePage(next: number) {
  page.value = next
  void load()
}

function applyFilters() {
  changePage(1)
}

function changePageSize(size: number) {
  pageSize.value = size
  setPersistedPageSize(size)
  changePage(1)
}

function openDialog(kind: NonNullable<typeof dialog.value>, template: AdminCouponTemplate | null) {
  selected.value = template
  dialog.value = kind
}

function openCreate() {
  openDialog('template', null)
}

async function openTemplateDialog(kind: 'template' | 'delete', id: number) {
  if (templateLoading.value || updatingStatuses.has(id)) return
  templateLoading.value = true
  try {
    const { data } = await adminCouponsAPI.getTemplate(id)
    if (disposed) return
    if (kind === 'delete') {
      revokeAvailable.value = false
      deleteReason.value = ''
      deleteError.value = ''
    }
    openDialog(kind, data)
  } catch (err) {
    appStore.showError(couponErrorMessage(err, t, t('admin.coupons.loadError')))
  } finally {
    templateLoading.value = false
  }
}

function closeDialog() {
  dialog.value = null
  selected.value = null
}

function onSaved() {
  closeDialog()
  void load()
}

async function confirmDelete() {
  const template = selected.value
  if (!template || !canDelete.value) return
  deleting.value = true
  deleteError.value = ''
  const reason = deleteReason.value
  const payload = revokeAvailable.value ? { revoke_available: true, ...(reason ? { reason } : {}) } : undefined
  try {
    const { data } = await adminCouponsAPI.deleteTemplate(template.id, payload)
    closeDialog()
    const message = data.revoked_count > 0 ? 'successRevoked' : data.mode === 'soft' ? 'successArchived' : 'success'
    appStore.showSuccess(t(`admin.coupons.deletion.${message}`, { count: formatNumber(data.revoked_count) }))
    await load()
  } catch (err) {
    const code = extractApiErrorCode(err)
    const metadata = extractApiErrorMetadata(err)
    const locked = Number(metadata?.locked_count)
    const available = Number(metadata?.available_count)
    if (code === 'COUPON_TEMPLATE_HAS_LOCKED_COUPONS' && locked > 0) {
      selected.value = { ...template, locked_count: locked }
    } else if (code === 'COUPON_TEMPLATE_HAS_AVAILABLE_COUPONS' && available > 0) {
      selected.value = { ...template, unexpired_available_count: available }
      revokeAvailable.value = false
    } else if (code === 'COUPON_TEMPLATE_NOT_FOUND') {
      closeDialog()
      appStore.showError(t('admin.coupons.errors.COUPON_TEMPLATE_NOT_FOUND'))
      await load()
    } else {
      deleteError.value = couponErrorMessage(err, t, t('admin.coupons.deletion.error'))
    }
  } finally {
    deleting.value = false
  }
}

async function changeStatus(template: AdminCouponTemplate, enabled: boolean) {
  if (updatingStatuses.has(template.id)) return
  updatingStatuses.add(template.id)
  try {
    const { data } = await adminCouponsAPI.setTemplateStatus(template.id, enabled ? 'active' : 'disabled')
    items.value = items.value.map(item => item.id === data.id ? data : item)
    appStore.showSuccess(t('admin.coupons.statusUpdated'))
    await load()
  } catch (err) {
    appStore.showError(couponErrorMessage(err, t, t('admin.coupons.statusError')))
  } finally {
    updatingStatuses.delete(template.id)
  }
}

onMounted(load)
onBeforeUnmount(() => {
  disposed = true
  request?.abort()
})
</script>
