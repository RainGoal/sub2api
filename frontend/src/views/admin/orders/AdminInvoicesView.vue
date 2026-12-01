<template>
  <AppLayout>
    <TablePageLayout>
      <template #filters>
        <div class="space-y-3">
          <div
            v-if="invoiceDisabled"
            class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-amber-200 bg-amber-50 px-4 py-2.5 text-sm text-amber-800 dark:border-amber-900 dark:bg-amber-900/20 dark:text-amber-300"
            role="status"
            data-testid="invoice-disabled-banner"
          >
            <span class="flex min-w-0 items-start gap-2">
              <Icon name="infoCircle" size="sm" class="mt-0.5 flex-shrink-0" />
              <span>{{ t('admin.invoices.disabledBanner') }}</span>
            </span>
            <router-link to="/admin/settings" class="font-medium underline-offset-2 hover:underline">
              {{ t('admin.invoices.goSettings') }}
            </router-link>
          </div>

          <div class="card space-y-3 p-3 sm:p-4">
            <div class="-mx-1 overflow-x-auto px-1 pb-0.5">
              <div class="flex min-w-max gap-1" role="tablist" :aria-label="t('admin.invoices.statusTabsLabel')">
                <button
                  v-for="tab in statusTabs"
                  :key="tab.value || 'all'"
                  type="button"
                  role="tab"
                  :aria-selected="filters.status === tab.value"
                  class="inline-flex items-center gap-1.5 whitespace-nowrap rounded-lg px-3 py-1.5 text-sm font-medium transition-colors"
                  :class="filters.status === tab.value
                    ? 'bg-primary-50 text-primary-700 ring-1 ring-primary-200 dark:bg-primary-900/30 dark:text-primary-300 dark:ring-primary-800'
                    : 'text-gray-600 hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-dark-700'"
                  :data-testid="`invoice-tab-${tab.value || 'all'}`"
                  @click="selectStatus(tab.value)"
                >
                  {{ tab.label }}
                  <span
                    class="min-w-[1.25rem] rounded-full px-1.5 text-center text-xs tabular-nums"
                    :class="tab.value === 'pending' && tab.count > 0
                      ? 'bg-red-500 font-semibold text-white dark:bg-red-500'
                      : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'"
                    :aria-label="t('admin.invoices.tabCount', { count: tab.count })"
                  >{{ tab.count }}</span>
                </button>
              </div>
            </div>

            <div class="flex flex-col gap-2 md:flex-row md:flex-wrap md:items-center">
              <Select
                v-model="filters.invoice_type"
                :options="typeOptions"
                class="w-full md:w-48"
                :aria-label="t('admin.invoices.filters.type')"
                @change="applyFilters"
              />
              <div class="flex min-w-0 flex-1 gap-2 md:max-w-2xl">
                <Select
                  v-model="searchField"
                  :options="searchFieldOptions"
                  class="w-32 flex-shrink-0 sm:w-36"
                  :aria-label="t('admin.invoices.search.fieldLabel')"
                  @change="onSearchFieldChange"
                />
                <div class="relative min-w-0 flex-1">
                  <Icon name="search" size="sm" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400" />
                  <input
                    v-model="keyword"
                    type="search"
                    class="input pl-9"
                    :placeholder="searchPlaceholder"
                    :aria-label="searchPlaceholder"
                    data-testid="invoice-search"
                    @input="debouncedApply"
                    @keydown.enter.prevent="applyFilters"
                  />
                </div>
              </div>
              <div class="flex items-center justify-end gap-2 md:ml-auto">
                <button v-if="hasFilters" type="button" class="btn btn-secondary" @click="resetFilters">
                  {{ t('common.reset') }}
                </button>
                <button
                  type="button"
                  class="btn btn-secondary"
                  :disabled="loading"
                  :title="t('common.refresh')"
                  :aria-label="t('common.refresh')"
                  data-testid="invoice-refresh"
                  @click="load()"
                >
                  <Icon name="refresh" size="md" :class="loading ? 'animate-spin' : ''" />
                </button>
              </div>
            </div>
            <p v-if="resolvedSearchHint" class="text-xs text-gray-500 dark:text-gray-400" data-testid="invoice-search-hint">
              {{ resolvedSearchHint }}
            </p>
          </div>
        </div>
      </template>

      <template #table>
        <DataTable :columns="columns" :data="items" :loading="loading" row-key="id" clickable-rows @row-click="openApplication">
          <template #cell-application_no="{ row }">
            <div class="min-w-0">
              <p class="font-mono text-xs font-medium text-gray-900 dark:text-white">{{ row.application_no }}</p>
              <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ formatTime(row.created_at) }}</p>
            </div>
          </template>
          <template #cell-user_email="{ row }">
            <div class="min-w-0">
              <p class="truncate text-sm text-gray-900 dark:text-gray-100">{{ row.user_email || '—' }}</p>
              <p class="text-xs text-gray-400 dark:text-gray-500">#{{ row.user_id }}</p>
            </div>
          </template>
          <template #cell-invoice_type="{ row }">
            <span class="badge" :class="row.invoice_type === 'special' ? 'badge-primary' : 'badge-gray'">
              {{ t(`admin.invoices.type.${row.invoice_type}Short`) }}
            </span>
          </template>
          <template #cell-title_name="{ row }">
            <div class="min-w-0 max-w-[18rem]">
              <p class="truncate text-sm font-medium text-gray-900 dark:text-white" :title="row.title_name">{{ row.title_name }}</p>
              <p class="truncate font-mono text-xs text-gray-500 dark:text-gray-400">
                {{ row.tax_id || t(`admin.invoices.titleType.${row.title_type}`) }}
              </p>
            </div>
          </template>
          <template #cell-total_amount_cny="{ row }">
            <div class="min-w-0">
              <p class="font-semibold tabular-nums text-gray-900 dark:text-white">{{ formatInvoiceCny(row.total_amount_cny) }}</p>
              <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.invoices.orderCount', { count: row.order_count }) }}</p>
            </div>
          </template>
          <template #cell-status="{ row }">
            <InvoiceStatusBadge :status="row.status" />
          </template>
          <template #cell-actions="{ row }">
            <button
              type="button"
              class="btn btn-sm"
              :class="needsAction(row.status) ? 'btn-primary' : 'btn-secondary'"
              :data-testid="`invoice-open-${row.id}`"
              @click.stop="openApplication(row)"
            >
              {{ needsAction(row.status) ? t('admin.invoices.process') : t('admin.invoices.view') }}
            </button>
          </template>
          <template #empty>
            <div class="flex flex-col items-center py-4 text-center" data-testid="invoice-empty">
              <Icon :name="forbidden ? 'lock' : loadError ? 'exclamationCircle' : 'inbox'" size="xl" class="mb-3 h-10 w-10 text-gray-400 dark:text-dark-500" />
              <p class="text-base font-medium text-gray-900 dark:text-gray-100">{{ emptyTitle }}</p>
              <p v-if="emptyHint" class="mt-1 max-w-md text-sm text-gray-500 dark:text-gray-400">{{ emptyHint }}</p>
              <button v-if="loadError && !forbidden" type="button" class="btn btn-secondary btn-sm mt-3" @click="load()">
                {{ t('common.tryAgain') }}
              </button>
            </div>
          </template>
        </DataTable>
      </template>

      <template #pagination>
        <Pagination
          v-if="pagination.total > 0"
          :page="pagination.page"
          :total="pagination.total"
          :page-size="pagination.page_size"
          @update:page="changePage"
          @update:page-size="changePageSize"
        />
      </template>
    </TablePageLayout>

    <InvoiceApplicationDialog :application-id="selectedId" @close="closeApplication" @changed="onApplicationChanged" />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import DataTable from '@/components/common/DataTable.vue'
import Pagination from '@/components/common/Pagination.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import type { Column } from '@/components/common/types'
import InvoiceStatusBadge from '@/components/admin/invoices/InvoiceStatusBadge.vue'
import InvoiceApplicationDialog from '@/components/admin/invoices/InvoiceApplicationDialog.vue'
import { invoiceErrorMessage, isInvoiceForbiddenError } from '@/components/admin/invoices/invoiceErrors'
import { getPersistedPageSize, setPersistedPageSize } from '@/composables/usePersistedPageSize'
import { formatDateTime } from '@/utils/format'
import {
  adminInvoicesAPI,
  type InvoiceApplication,
  type InvoiceApplicationStatus,
  type InvoiceType
} from '@/api/admin/invoices'
import {
  INVOICE_APPLICATION_STATUSES,
  buildInvoiceSearchParams,
  formatInvoiceCny,
  sumInvoiceStatusCounts,
  type InvoiceSearchField
} from '@/utils/invoice'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const SEARCH_FIELDS: InvoiceSearchField[] = ['auto', 'application_no', 'title', 'user_email']
const INVOICE_TYPES: InvoiceType[] = ['normal', 'special']

function queryString(value: unknown): string {
  return typeof value === 'string' ? value : Array.isArray(value) && typeof value[0] === 'string' ? value[0] : ''
}

function queryApplicationId(): number | null {
  const id = Number(queryString(route.query.application_id))
  return Number.isInteger(id) && id > 0 ? id : null
}

const initialStatus = queryString(route.query.status)
const initialType = queryString(route.query.invoice_type)

const items = ref<InvoiceApplication[]>([])
const statusCounts = ref<Partial<Record<InvoiceApplicationStatus, number>>>({})
const loading = ref(false)
const loadError = ref('')
const forbidden = ref(false)
const invoiceDisabled = ref(false)
const filters = reactive({
  status: (INVOICE_APPLICATION_STATUSES as string[]).includes(initialStatus) ? initialStatus : '',
  invoice_type: (INVOICE_TYPES as string[]).includes(initialType) ? initialType : ''
})
const searchField = ref<InvoiceSearchField>('auto')
const keyword = ref('')
const pagination = reactive({ page: 1, page_size: getPersistedPageSize(), total: 0 })
const selectedId = ref<number | null>(queryApplicationId())
let requestSeq = 0
let debounceTimer: ReturnType<typeof setTimeout> | null = null

const statusTabs = computed(() => [
  { value: '', label: t('admin.invoices.status.all'), count: sumInvoiceStatusCounts(statusCounts.value) },
  ...INVOICE_APPLICATION_STATUSES.map((status) => ({
    value: status as string,
    label: t(`admin.invoices.status.${status}`),
    count: statusCounts.value[status] ?? 0
  }))
])

const typeOptions = computed(() => [
  { value: '', label: t('admin.invoices.type.all') },
  { value: 'normal', label: t('admin.invoices.type.normal') },
  { value: 'special', label: t('admin.invoices.type.special') }
])

const searchFieldOptions = computed(() => SEARCH_FIELDS.map((field) => ({
  value: field,
  label: t(`admin.invoices.search.fields.${field}`)
})))

const searchPlaceholder = computed(() => t(`admin.invoices.search.placeholders.${searchField.value}`))

const resolvedSearchHint = computed(() => {
  if (searchField.value !== 'auto' || !keyword.value.trim()) return ''
  const params = buildInvoiceSearchParams('auto', keyword.value)
  const field: InvoiceSearchField = params.user_email ? 'user_email' : params.application_no ? 'application_no' : 'title'
  return t('admin.invoices.search.autoResolved', { field: t(`admin.invoices.search.fields.${field}`) })
})

const hasFilters = computed(() => !!filters.invoice_type || !!keyword.value.trim() || searchField.value !== 'auto')

const columns = computed<Column[]>(() => [
  { key: 'application_no', label: t('admin.invoices.columns.application') },
  { key: 'user_email', label: t('admin.invoices.columns.user') },
  { key: 'invoice_type', label: t('admin.invoices.columns.type') },
  { key: 'title_name', label: t('admin.invoices.columns.title') },
  { key: 'total_amount_cny', label: t('admin.invoices.columns.amount') },
  { key: 'status', label: t('admin.invoices.columns.status') },
  { key: 'actions', label: t('admin.invoices.columns.actions') }
])

const emptyTitle = computed(() => {
  if (forbidden.value) return t('admin.invoices.errors.forbidden')
  if (loadError.value) return t('admin.invoices.loadFailed')
  return hasFilters.value || filters.status ? t('admin.invoices.emptyFiltered') : t('admin.invoices.empty')
})

const emptyHint = computed(() => {
  if (forbidden.value) return t('admin.invoices.forbiddenHint')
  if (loadError.value) return loadError.value
  return hasFilters.value || filters.status ? t('admin.invoices.emptyFilteredHint') : t('admin.invoices.emptyHint')
})

function needsAction(status: string): boolean {
  return status === 'pending' || status === 'processing'
}

function formatTime(value: string | null | undefined): string {
  return value ? formatDateTime(value) || '—' : '—'
}

async function load(options: { silent?: boolean } = {}) {
  const seq = ++requestSeq
  if (!options.silent) loading.value = true
  loadError.value = ''
  forbidden.value = false
  try {
    const result = await adminInvoicesAPI.listApplications({
      page: pagination.page,
      page_size: pagination.page_size,
      status: filters.status || undefined,
      invoice_type: filters.invoice_type || undefined,
      ...buildInvoiceSearchParams(searchField.value, keyword.value)
    })
    if (seq !== requestSeq) return
    items.value = result.items ?? []
    pagination.total = result.total ?? 0
    statusCounts.value = result.status_counts ?? {}
    // Processing can empty the last page of a filtered view; step back to a page with rows.
    const lastPage = Math.max(1, Math.ceil(pagination.total / pagination.page_size))
    if (items.value.length === 0 && pagination.page > lastPage) {
      pagination.page = lastPage
      void load(options)
    }
  } catch (error) {
    if (seq !== requestSeq) return
    items.value = []
    forbidden.value = isInvoiceForbiddenError(error)
    loadError.value = invoiceErrorMessage(error, t, t('admin.invoices.loadFailed'))
  } finally {
    if (seq === requestSeq) loading.value = false
  }
}

function applyFilters() {
  if (debounceTimer) clearTimeout(debounceTimer)
  debounceTimer = null
  pagination.page = 1
  void load()
}

function debouncedApply() {
  if (debounceTimer) clearTimeout(debounceTimer)
  debounceTimer = setTimeout(applyFilters, 350)
}

function onSearchFieldChange() {
  if (keyword.value.trim()) applyFilters()
}

function selectStatus(status: string) {
  if (filters.status === status) return
  filters.status = status
  applyFilters()
}

function resetFilters() {
  filters.invoice_type = ''
  searchField.value = 'auto'
  keyword.value = ''
  applyFilters()
}

function changePage(page: number) {
  pagination.page = page
  void load()
}

function changePageSize(size: number) {
  pagination.page_size = size
  pagination.page = 1
  setPersistedPageSize(size)
  void load()
}

function openApplication(row: InvoiceApplication) {
  selectedId.value = row.id
}

function closeApplication() {
  selectedId.value = null
  if (route.query.application_id !== undefined) {
    const rest = { ...route.query }
    delete rest.application_id
    void router.replace({ query: rest })
  }
}

function onApplicationChanged(updated: InvoiceApplication) {
  const index = items.value.findIndex((item) => item.id === updated.id)
  if (index >= 0) items.value.splice(index, 1, { ...items.value[index], ...updated })
  // Status counts and filtered rows depend on the new state; refresh without a skeleton.
  void load({ silent: true })
}

async function checkInvoiceEnabled() {
  try {
    const config = await adminInvoicesAPI.getConfig()
    invoiceDisabled.value = !config.enabled
  } catch {
    // The list shows its own error state; the banner is only a hint.
    invoiceDisabled.value = false
  }
}

watch(() => route.query.application_id, () => {
  const id = queryApplicationId()
  if (id !== null) selectedId.value = id
})

onMounted(() => {
  void load()
  void checkInvoiceEnabled()
})

onBeforeUnmount(() => {
  if (debounceTimer) clearTimeout(debounceTimer)
})
</script>
