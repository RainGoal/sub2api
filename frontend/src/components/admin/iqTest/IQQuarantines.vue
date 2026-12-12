<template>
  <section role="tabpanel" :aria-label="t('admin.iqTests.quarantines')" class="space-y-3 text-sm">
    <form class="flex flex-wrap items-end gap-3" @submit.prevent="search">
      <label>
        <span class="input-label">{{ t('common.status') }}</span>
        <select v-model="draft.status" class="input">
          <option :value="undefined">{{ t('common.all') }}</option>
          <option v-for="status in statuses" :key="status" :value="status">{{ t('admin.iqTests.states.' + status) }}</option>
        </select>
      </label>
      <label><span class="input-label">{{ t('admin.iqTests.accountId') }}</span>
        <input v-model.number="draft.account_id" type="number" class="input w-36" min="1" /></label>
      <label><span class="input-label">{{ t('admin.iqTests.groupId') }}</span>
        <input v-model.number="draft.group_id" type="number" class="input w-36" min="1" /></label>
      <button type="submit" class="btn btn-secondary" :disabled="busy">{{ t('common.search') }}</button>
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="reset">{{ t('common.reset') }}</button>
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="load(page)">{{ t('common.refresh') }}</button>
    </form>
    <p class="text-gray-600 dark:text-gray-400">{{ t('admin.iqTests.overrideHint') }}</p>
    <p v-if="error" role="alert" class="break-words text-red-700 dark:text-red-400">{{ error }}</p>
    <p v-if="loading" role="status">{{ t('common.loading') }}</p>
    <p v-else-if="!rows.length && !error" class="py-6 text-gray-500 dark:text-gray-400">{{ t('admin.iqTests.noQuarantines') }}</p>
    <article v-for="row in rows" v-show="!loading" :key="row.id" class="space-y-3 rounded-lg border border-gray-200 p-4 dark:border-dark-700">
      <header class="flex flex-wrap items-center gap-2">
        <h3 class="break-all font-semibold">{{ row.account_name }} #{{ row.account_id }}</h3>
        <span class="rounded bg-gray-100 px-2 py-1 text-xs dark:bg-dark-800">{{ t('admin.iqTests.states.' + row.status) }}</span>
        <span v-if="row.manual_override" class="text-amber-700 dark:text-amber-300">{{ t('admin.iqTests.manualIQ') }}</span>
        <span :class="row.effective_schedulable ? 'text-emerald-700 dark:text-emerald-300' : 'text-amber-700 dark:text-amber-300'">
          {{ t(row.effective_schedulable ? 'admin.iqTests.available' : 'admin.iqTests.unavailable') }}
        </span>
        <span class="text-xs text-gray-600 dark:text-gray-400">{{ t('admin.iqTests.quarantineId') }} #{{ row.id }} · {{ date(row.created_at) }}</span>
      </header>
      <div class="grid gap-3 break-words sm:grid-cols-2 xl:grid-cols-3">
        <div class="min-w-0 space-y-1">
          <p>{{ row.schedule_name || '#' + row.schedule_id }} · {{ row.group_name }} #{{ row.group_id }}</p>
          <p class="font-medium">{{ t(row.scope === 'group' ? 'admin.iqTests.groupScope' : 'admin.iqTests.accountScope') }}</p>
          <p>{{ row.model_id }} · {{ row.prompt_name || '#' + row.prompt_id }}</p>
          <p v-if="row.affected_group_ids?.length">{{ t('admin.iqTests.affected') }} {{ row.affected_group_ids.join(', ') }}</p>
          <p v-if="row.spare_count != null">{{ t('admin.iqTests.spareCount', { count: row.spare_count }) }}</p>
          <button type="button" class="text-primary-700 underline dark:text-primary-300" @click="emit('detail', row.source_run_id)">
            {{ t('admin.iqTests.sourceRun') }} #{{ row.source_run_id }}
          </button>
        </div>
        <div class="space-y-1">
          <p v-if="row.reason">{{ te('admin.iqTests.reasons.' + row.reason) ? t('admin.iqTests.reasons.' + row.reason) : row.reason }}</p>
          <p>{{ t('admin.iqTests.autoScore') }} {{ row.score ?? '–' }} · {{ t('admin.iqTests.baselineScore', { score: row.baseline_score ?? '–' }) }}</p>
          <p v-if="row.released_at">{{ t('admin.iqTests.releasedAt') }} {{ date(row.released_at) }}</p>
          <p v-if="row.mail_status">{{ t('admin.iqTests.mail.' + row.mail_status) }}
            <button v-if="row.mail_status === 'failed'" type="button" class="underline" :disabled="busy" @click="act(row, 'resend')">{{ t('admin.iqTests.resend') }}</button>
          </p>
        </div>
        <div v-if="row.status !== 'observed'" class="space-y-1 tabular-nums">
          <p>{{ t('admin.iqTests.passes') }} {{ row.consecutive_passes }} / {{ row.recovery_passes }}</p>
          <p v-if="active(row)">{{ t('admin.iqTests.nextRetest') }} {{ date(row.next_run_at) }} · <code>{{ row.recovery_cron }}</code></p>
          <button v-if="row.last_run_id" type="button" class="mr-3 underline" @click="emit('detail', row.last_run_id)">
            {{ t('admin.iqTests.latestScore', { score: row.last_score ?? '–' }) }} #{{ row.last_run_id }}
          </button>
          <button type="button" class="underline" @click="emit('history', row.id)">{{ t('admin.iqTests.retestHistory') }}</button>
        </div>
      </div>
      <fieldset v-if="active(row) || row.manual_override" class="flex flex-wrap gap-2" :disabled="loading">
        <IQOverrideActions :account-id="row.account_id" :manual="row.manual_override" :schedulable="row.schedulable"
          :group-id="row.scope === 'group' ? (row.group_id ?? 0) : undefined" @changed="load(page)" />
        <template v-if="active(row) && !row.manual_override">
          <button type="button" class="btn btn-secondary btn-sm" :disabled="acting" @click="act(row, row.status === 'active' ? 'pause' : 'resume')">
            {{ t(row.status === 'active' ? 'admin.iqTests.pause' : 'admin.iqTests.resume') }}
          </button>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="acting || !row.schedulable" @click="act(row, 'retest')">{{ t('admin.iqTests.retestNow') }}</button>
        </template>
      </fieldset>
    </article>
    <div v-if="total > pageSize || page > 1" class="flex items-center justify-end gap-3">
      <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || page === 1" @click="load(page - 1)">{{ t('admin.iqTests.previous') }}</button>
      {{ page }} / {{ Math.ceil(total / pageSize) }}
      <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || page * pageSize >= total" @click="load(page + 1)">{{ t('admin.iqTests.next') }}</button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { iqTestsAPI, type IQQuarantine, type IQQuarantineFilters } from '@/api/admin/iqTests'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import IQOverrideActions from './IQOverrideActions.vue'

const props = defineProps<{ accountId?: number; groupId?: number }>()
const emit = defineEmits<{ history: [id: number]; detail: [id: number] }>()
const { t, te, locale } = useI18n()
const app = useAppStore()
const statuses = ['active', 'paused', 'manual', 'observed', 'released']
const rows = ref<IQQuarantine[]>([])
const draft = ref<Partial<IQQuarantineFilters>>({})
let filters: Partial<IQQuarantineFilters> = {}
const pageSize = 20
const page = ref(1)
const total = ref(0)
const loading = ref(false)
const acting = ref(false)
const busy = computed(() => loading.value || acting.value)
const error = ref('')
let request = 0

watch(() => [props.accountId, props.groupId], ([account_id, group_id]) => {
  draft.value = { account_id, group_id }
  search()
}, { immediate: true })

function active(row: IQQuarantine) {
  return ['active', 'manual', 'paused'].includes(row.status)
}

function date(value: string | null) {
  return value ? new Date(value).toLocaleString(locale.value) : '–'
}

function reset() {
  draft.value = {}
  search()
}

function search() {
  filters = Object.fromEntries(Object.entries(draft.value).filter(([, value]) => Boolean(value)))
  void load(1)
}

function message(err: unknown, key: string) {
  return err && typeof err === 'object' && 'status' in err && err.status === 403
    ? t('admin.iqTests.forbidden') : extractApiErrorMessage(err, t(key))
}

async function load(target: number) {
  const version = ++request
  loading.value = true
  error.value = ''
  try {
    const result = await iqTestsAPI.listQuarantines({ ...filters, page: target, page_size: pageSize })
    if (version !== request) return
    rows.value = result.items
    page.value = target
    total.value = result.total
  } catch (err) {
    if (version !== request) return
    rows.value = []
    error.value = message(err, 'admin.iqTests.loadError')
  } finally {
    if (version === request) loading.value = false
  }
}

async function act(row: IQQuarantine, action: 'pause' | 'resume' | 'retest' | 'resend') {
  if (busy.value) return
  acting.value = true
  try {
    if (action === 'retest') {
      const run = await iqTestsAPI.retest(row.id)
      app.showSuccess(t('admin.iqTests.retesting', { id: run.id }))
    } else if (action === 'resend') {
      await iqTestsAPI.resendNotification(row.id)
      app.showSuccess(t('admin.iqTests.emailAccepted'))
    } else {
      await iqTestsAPI.changeRetesting(row.id, action)
    }
    await load(page.value)
  } catch (err) {
    app.showError(message(err, 'admin.iqTests.saveError'))
  } finally {
    acting.value = false
  }
}
</script>
