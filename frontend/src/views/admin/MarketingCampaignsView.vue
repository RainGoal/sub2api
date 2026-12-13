<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import AppLayout from '@/components/layout/AppLayout.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import DataTable from '@/components/common/DataTable.vue'
import Pagination from '@/components/common/Pagination.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { marketing, marketingError, statuses, type Campaign, type Operation } from '@/api/admin/marketing'
import { createInput, localTime, validate } from './marketing/model'
import CampaignEditor from './marketing/CampaignEditor.vue'
import StatsPanel from './marketing/StatsPanel.vue'
import OptOuts from './marketing/OptOuts.vue'

const { t } = useI18n()
const app = useAppStore()
const rows = ref<Campaign[]>([])
const total = ref(0)
const page = ref(1)
const search = ref('')
const status = ref('')
const busy = ref(false)
const loading = ref(false)
const error = ref('')
const selected = ref<Campaign>()
const mode = ref<'create' | 'edit' | 'preview' | 'reuse'>()
const panel = ref<'copy' | 'stats' | 'optOut' | Operation>()
const name = ref('')
const problem = ref('')
let opener: HTMLElement | null = null
const columns = computed(() => ['name','status','priority','audience','starts_at','actions'].map(key => ({
  key, label: t('marketing.' + key), sortable: false
})))

let seq = 0
async function load(n = 1) {
  const request = ++seq
  loading.value = true
  error.value = ''
  try {
    const result = await marketing.list(n, search.value.trim(), status.value)
    if (request !== seq) return
    rows.value = result.items
    total.value = result.total
    page.value = result.page
  } catch (e) {
    if (request !== seq) return
    rows.value = []
    total.value = 0
    error.value = marketingError(e, t)
  } finally { if (request === seq) loading.value = false }
}
async function open(key: NonNullable<typeof mode.value>, row?: Campaign) {
  if (busy.value) return
  opener = document.activeElement as HTMLElement | null
  busy.value = true
  try {
    selected.value = row ? await marketing.get(row.id) : undefined
    mode.value = key
  } catch (e) { app.showError(marketingError(e, t)) }
  finally { busy.value = false }
}
function promptAction(row: Campaign, action: NonNullable<typeof panel.value>) {
  selected.value = row
  panel.value = action
  name.value = row.name + ' · ' + t('marketing.copy')
  problem.value = ''
}
async function confirm() {
  const row = selected.value
  const action = panel.value
  if (!row || !action || action === 'stats' || action === 'optOut' || busy.value) return
  if (action === 'publish') {
    const issue = validate(createInput(row), true)
    if (issue) { problem.value = t('marketing.' + issue); return }
  }
  busy.value = true
  try {
    if (action === 'copy') await marketing.copy(row, name.value.trim())
    else await marketing.status(row, action)
    panel.value = undefined
    saved(action === 'copy', action === 'delete')
  } catch (e) { problem.value = marketingError(e, t) }
  finally { busy.value = false }
}
function closeEditor() {
  mode.value = undefined
  void nextTick(() => opener?.focus())
}
function saved(created = mode.value === 'create' || mode.value === 'reuse', deleted = false) {
  if (mode.value) closeEditor()
  if (created) {
    search.value = ''
    status.value = ''
  }
  app.showSuccess(t(deleted ? 'marketing.deleted' : 'marketing.saved'))
  const previous = deleted && rows.value.length === 1 && page.value > 1
  void load(created ? 1 : previous ? page.value - 1 : page.value)
}
onMounted(() => load())
</script>

<template>
  <AppLayout>
    <TablePageLayout>
      <template #filters>
        <div class="flex flex-wrap items-center gap-2">
          <input v-model="search" class="input sm:!w-56" type="search" :placeholder="t('marketing.name')" @keyup.enter="load()">
          <select v-model="status" class="input !w-auto" :aria-label="t('marketing.status')" @change="load()">
            <option value="">{{ t('marketing.allStatuses') }}</option>
            <option v-for="key in statuses" :key="key" :value="key">{{ t('marketing.' + key) }}</option>
          </select>
          <button class="btn btn-secondary" :disabled="loading" @click="load()">{{ t('marketing.search') }}</button>
          <button class="btn btn-secondary sm:ml-auto" @click="panel = 'optOut'">{{ t('marketing.optOut') }}</button>
          <button class="btn btn-primary" :disabled="busy" @click="open('create')"><Icon name="plus" size="sm" />{{ t('marketing.create') }}</button>
        </div>
      </template>
      <template #table>
        <DataTable :columns="columns" :data="rows" :loading="loading" :sticky-actions-column="false">
          <template #empty>
            <p v-if="error" role="alert" class="text-red-500">{{ error }} <button class="btn btn-secondary" @click="load()">{{ t('marketing.retry') }}</button></p>
            <p v-else>{{ t('marketing.empty') }}</p>
          </template>
          <template #cell-name="{ row }">
            <div class="max-w-52 truncate font-medium" :title="row.name">{{ row.name }}</div>
            <small>#{{ row.id }} · {{ t('marketing.' + row.creative.template) }}</small>
          </template>
          <template #cell-status="{ value }">
            <span class="badge" :class="value === 'active' ? 'badge-success' : value === 'scheduled' ? 'badge-primary' : 'badge-gray'">{{ t('marketing.' + value) }}</span>
          </template>
          <template #cell-audience="{ row }">
            {{ t('marketing.' + row.audience.type) }}
            <small v-if="row.audience.allowlist_enabled" class="block">{{ t('marketing.allow_user_ids') }} · {{ row.audience.allow_user_ids.length }}</small>
          </template>
          <template #cell-starts_at="{ row }">
            <div v-for="time in [row.starts_at,row.ends_at]" :key="String(time)" class="text-xs tabular-nums">{{ localTime(time).replace('T',' ') || '–' }}</div>
          </template>
          <template #cell-actions="{ row }">
            <fieldset :disabled="busy" class="flex max-w-80 flex-wrap items-center gap-x-3 gap-y-2 text-primary-700 dark:text-primary-300">
              <button @click="open('preview',row)">{{ t('marketing.preview') }}</button>
              <button v-if="row.status !== 'ended'" @click="open('edit',row)">{{ t('marketing.edit') }}</button>
              <button @click="promptAction(row,'copy')">{{ t('marketing.copy') }}</button>
              <button @click="open('reuse',row)">{{ t('marketing.reuse') }}</button>
              <button @click="promptAction(row,'stats')">{{ t('marketing.stats') }}</button>
              <button v-if="['draft','paused'].includes(row.status)" @click="promptAction(row,'publish')">{{ t(row.status === 'draft' ? 'marketing.publish' : 'marketing.resume') }}</button>
              <button v-if="['scheduled','active'].includes(row.status)" @click="promptAction(row,'pause')">{{ t('marketing.pause') }}</button>
              <button v-if="!['draft','ended'].includes(row.status)" class="text-red-500" @click="promptAction(row,'end')">{{ t('marketing.end') }}</button>
              <button v-if="row.status === 'ended'" class="text-red-600 dark:text-red-400" @click="promptAction(row,'delete')">{{ t('marketing.delete') }}</button>
            </fieldset>
          </template>
        </DataTable>
      </template>
      <template #pagination>
        <Pagination v-if="total" :page="page" :page-size="20" :total="total" :show-page-size-selector="false" @update:page="load" />
      </template>
    </TablePageLayout>
    <CampaignEditor v-if="mode" :mode="mode" :source="selected" @close="closeEditor" @saved="saved" />
    <BaseDialog :show="!!panel" :title="panel ? t('marketing.' + panel) : ''" :width="panel === 'stats' ? 'extra-wide' : 'normal'" @close="!busy && (panel = undefined)">
      <OptOuts v-if="panel === 'optOut'" />
      <StatsPanel v-else-if="panel === 'stats' && selected" :id="selected.id" />
      <div v-else-if="panel && selected" class="space-y-4">
        <strong>{{ selected.name }}</strong>
        <p>{{ t('marketing.' + panel + 'Hint') }}</p>
        <label v-if="panel === 'copy'" class="block">{{ t('marketing.name') }}<input v-model="name" class="input"></label>
        <p v-if="panel === 'publish'">{{ localTime(selected.starts_at).replace('T',' ') }} UTC+8 · {{ t('marketing.' + selected.audience.type) }}</p>
        <p v-if="panel === 'publish' && selected.audience.allowlist_enabled && !selected.audience.allow_user_ids.length" class="text-amber-600">{{ t('marketing.allowlist_empty') }}</p>
        <p v-if="problem" role="alert" class="text-red-500">{{ problem }}</p>
        <button class="btn" :class="panel === 'delete' ? 'btn-danger' : 'btn-primary'" :disabled="busy || (panel === 'copy' && !name.trim())" @click="confirm">{{ t(panel === 'delete' ? 'marketing.delete' : 'marketing.confirm') }}</button>
      </div>
    </BaseDialog>
  </AppLayout>
</template>
