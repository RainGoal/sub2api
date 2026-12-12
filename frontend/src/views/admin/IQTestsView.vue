<template>
  <AppLayout>
    <div class="space-y-4">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <h1 class="text-xl font-semibold">{{ t('admin.iqTests.title') }}</h1>
        <button type="button" class="btn btn-secondary" @click="openSettings">{{ t('admin.iqTests.settings') }}</button>
      </div>
      <div class="flex flex-wrap gap-1 border-b border-gray-200 dark:border-dark-700" role="tablist" :aria-label="t('admin.iqTests.title')">
        <button v-for="tab in tabs" :key="tab" type="button" role="tab" :aria-selected="selectedTab === tab"
          class="border-b-2 px-3 py-2 text-sm font-medium" :class="selectedTab === tab ? 'border-primary-600 text-primary-700 dark:text-primary-300' : 'border-transparent text-gray-500 dark:text-gray-400'" @click="selectedTab = tab">
          {{ t('admin.iqTests.' + tab) }}
        </button>
      </div>
      <section v-if="selectedTab === 'records'" role="tabpanel" :aria-label="t('admin.iqTests.records')" class="space-y-3">
        <IQGroupOverview :items="overview" :loading="loadingOverview" :error="overviewError" @select="filterOverview" />
        <form class="grid gap-2 sm:grid-cols-2 lg:grid-cols-4 xl:grid-cols-7" @submit.prevent="applyFilters">
          <label><span class="input-label">{{ t('admin.iqTests.groupId') }}</span><input v-model.number="draft.group_id" class="input" type="number" min="1" /></label>
          <label><span class="input-label">{{ t('admin.iqTests.accountId') }}</span><input v-model.number="draft.account_id" class="input" type="number" min="1" /></label>
          <label><span class="input-label">{{ t('admin.iqTests.scheduleId') }}</span><input v-model.number="draft.schedule_id" class="input" type="number" min="1" /></label>
          <label><span class="input-label">{{ t('admin.iqTests.quarantineId') }}</span><input v-model.number="draft.quarantine_id" class="input" type="number" min="1" /></label>
          <label><span class="input-label">{{ t('admin.iqTests.batchId') }}</span><input v-model.trim="draft.batch_id" class="input" maxlength="64" /></label>
          <label><span class="input-label">{{ t('admin.iqTests.model') }}</span><input v-model.trim="draft.model" class="input" /></label>
          <label><span class="input-label">{{ t('admin.iqTests.prompt') }}</span>
            <select v-model="draft.prompt_id" class="input">
              <option :value="undefined">{{ t('common.all') }}</option>
              <option v-for="prompt in prompts" :key="prompt.id" :value="prompt.id">{{ prompt.name }}</option>
            </select>
          </label>
          <label><span class="input-label">{{ t('common.status') }}</span>
            <select v-model="draft.status" class="input">
              <option :value="undefined">{{ t('common.all') }}</option>
              <option v-for="status in statuses" :key="status" :value="status">{{ t('admin.iqTests.statuses.' + status) }}</option>
            </select>
          </label>
          <label><span class="input-label">{{ t('admin.iqTests.verdict') }}</span>
            <select v-model="draft.admin_verdict" class="input">
              <option :value="undefined">{{ t('common.all') }}</option>
              <option v-for="value in verdicts" :key="value" :value="value">{{ t('admin.iqTests.verdicts.' + value) }}</option>
            </select>
          </label>
          <label><span class="input-label">{{ t('admin.iqTests.autoVerdict') }}</span>
            <select v-model="draft.auto_verdict" class="input">
              <option :value="undefined">{{ t('common.all') }}</option>
              <option v-for="value in verdicts" :key="value" :value="value">{{ t('admin.iqTests.verdicts.' + value) }}</option>
            </select>
          </label>
          <div class="flex flex-wrap items-end gap-2 xl:col-span-1">
            <button type="submit" class="btn btn-secondary" :disabled="loadingRuns">{{ t('common.search') }}</button>
            <button type="button" class="btn btn-secondary" :disabled="loadingRuns" @click="resetFilters">{{ t('common.reset') }}</button>
          </div>
        </form>
        <div class="flex flex-wrap items-center gap-3">
          <button type="button" class="btn btn-primary btn-sm" :disabled="selection.length < 2 || comparing" @click="compare">
            {{ t('admin.iqTests.compare', { count: selection.length }) }}
          </button>
          <button v-if="selection.length" type="button" class="btn btn-secondary btn-sm" @click="selection = []">{{ t('admin.iqTests.clearSelection') }}</button>
        </div>
        <p v-if="runsError" class="text-sm text-red-700 dark:text-red-400" role="alert">{{ runsError }}</p>
        <p v-else-if="loadingRuns" class="text-sm text-gray-500" role="status">{{ t('common.loading') }}</p>
        <p v-else-if="runs.length === 0" class="py-6 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.iqTests.noRuns') }}</p>
        <div v-else class="overflow-x-auto rounded-lg border border-gray-200 dark:border-dark-700">
          <table class="w-full min-w-[64rem] text-left text-sm">
            <thead class="bg-gray-50 text-xs text-gray-600 dark:bg-dark-800 dark:text-gray-300">
              <tr>
                <th class="px-3 py-2"><span class="sr-only">{{ t('admin.iqTests.selectRun') }}</span></th>
                <th class="px-3 py-2">{{ t('admin.iqTests.runId') }}</th>
                <th class="px-3 py-2">{{ t('admin.iqTests.target') }}</th>
                <th class="px-3 py-2">{{ t('admin.iqTests.model') }}</th>
                <th class="px-3 py-2">{{ t('admin.iqTests.prompt') }}</th>
                <th class="px-3 py-2">{{ t('common.status') }}</th>
                <th class="px-3 py-2">{{ t('admin.iqTests.autoEvaluation') }}</th>
                <th class="px-3 py-2">{{ t('admin.iqTests.judgePanel') }}</th>
                <th class="px-3 py-2">{{ t('admin.iqTests.verdict') }}</th>
                <th class="px-3 py-2">{{ t('admin.iqTests.started') }}</th>
                <th class="px-3 py-2">{{ t('common.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr v-for="run in runs" :key="run.id">
                <td class="px-3 py-2">
                  <input v-model="selection" type="checkbox" :value="run.id" :disabled="selection.length >= 4 && !selection.includes(run.id)"
                    :aria-label="t('admin.iqTests.selectNamedRun', { id: run.id })" />
                </td>
                <td class="px-3 py-2 tabular-nums">#{{ run.id }}
                  <span v-if="run.trigger_source === 'iq_recovery'" class="block text-xs">{{ t('admin.iqTests.retest') }}</span>
                </td>
                <td class="px-3 py-2">{{ targetLabel(run) }}</td>
                <td class="max-w-48 break-all px-3 py-2">{{ run.requested_model }}</td>
                <td class="max-w-44 break-words px-3 py-2">{{ run.prompt_snapshot?.name || prompts.find(prompt => prompt.id === run.prompt_id)?.name || '–' }}</td>
                <td class="px-3 py-2">
                  <span class="inline-flex items-center gap-1.5" :class="{ 'text-primary-700 dark:text-primary-300': run.status === 'running' }">
                    <span v-if="run.status === 'running'" class="h-2 w-2 animate-pulse rounded-full bg-current" aria-hidden="true"></span>
                    {{ t('admin.iqTests.statuses.' + run.status) }}
                  </span>
                </td>
                <td class="px-3 py-2">
                  <div class="flex flex-wrap items-center gap-1.5">
                    <span class="font-medium tabular-nums">{{ run.auto_score == null ? '–' : n(run.auto_score, { maximumFractionDigits: 1 }) }}</span>
                    <IQVerdictBadge :verdict="run.auto_verdict" />
                  </div>
                </td>
                <td class="px-3 py-2">
                  <span class="text-xs" :class="iqJudgeIsActive(run.judge_status) ? 'text-primary-700 dark:text-primary-300' : 'text-gray-600 dark:text-gray-400'">
                    {{ t('admin.iqTests.judgeStatuses.' + (run.judge_status ?? 'skipped')) }}
                  </span>
                </td>
                <td class="px-3 py-2">
                  <IQVerdictBadge v-if="run.admin_verdict" :verdict="run.admin_verdict" />
                  <span v-else>–</span>
                  <span v-if="run.is_public" class="block text-xs text-primary-700 dark:text-primary-300">{{ t('admin.iqTests.publicRun') }}</span>
                </td>
                <td class="whitespace-nowrap px-3 py-2 tabular-nums">{{ run.started_at ? d(new Date(run.started_at)) : '–' }}</td>
                <td class="space-x-2 whitespace-nowrap px-3 py-2">
                  <button type="button" class="font-medium text-primary-700 dark:text-primary-300" :disabled="loadingDetail" @click="openDetail(run.id)">{{ t('admin.iqTests.details') }}</button>
                  <button type="button" class="text-red-700 dark:text-red-400" @click="pendingDelete = { type: 'run', id: run.id }">{{ t('common.delete') }}</button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-if="total > pageSize" class="flex items-center justify-end gap-3 text-sm">
          <button type="button" class="btn btn-secondary btn-sm" :disabled="page <= 1 || loadingRuns" @click="loadRuns(page - 1)">{{ t('admin.iqTests.previous') }}</button>
          <span>{{ page }} / {{ Math.ceil(total / pageSize) }}</span>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="page * pageSize >= total || loadingRuns" @click="loadRuns(page + 1)">{{ t('admin.iqTests.next') }}</button>
        </div>
      </section>
      <section v-else-if="selectedTab === 'schedules'" role="tabpanel" :aria-label="t('admin.iqTests.schedules')">
        <IQScheduleList :prompts="prompts" :initial-group-id="scheduleGroupId" @history="openScheduleHistory" />
      </section>
      <IQQuarantines v-else-if="selectedTab === 'quarantines'" :account-id="quarantineAccountId"
        :group-id="scheduleGroupId" @detail="openDetail" @history="openQuarantineHistory" />
      <section v-else role="tabpanel" :aria-label="t('admin.iqTests.bank')" class="space-y-3">
        <button type="button" class="btn btn-primary" :disabled="loadingPrompts" @click="editor = {}">{{ t('admin.iqTests.newPrompt') }}</button>
        <p v-if="promptsError" class="text-sm text-red-700 dark:text-red-400" role="alert">{{ promptsError }}</p>
        <p v-else-if="loadingPrompts" class="text-sm text-gray-500" role="status">{{ t('common.loading') }}</p>
        <p v-else-if="!prompts.length" class="text-sm text-gray-500">{{ t('admin.iqTests.noPrompts') }}</p>
        <ul v-else class="divide-y divide-gray-200 border-y border-gray-200 dark:divide-dark-700 dark:border-dark-700">
          <li v-for="prompt in prompts" :key="prompt.id" class="flex flex-wrap items-center justify-between gap-3 py-3">
            <div class="min-w-0">
              <p class="break-words font-medium">{{ prompt.name }}</p>
              <p class="break-words text-sm text-gray-600 dark:text-gray-400">
                {{ t('admin.iqTests.categories.' + prompt.category) }} · {{ t('admin.iqTests.modes.' + prompt.render_mode) }} ·
                {{ t(prompt.is_builtin ? 'admin.iqTests.builtIn' : 'admin.iqTests.custom') }} ·
                {{ t(prompt.enabled ? 'admin.iqTests.enabled' : 'admin.iqTests.inactive') }}
              </p>
            </div>
            <div class="flex flex-wrap gap-2">
              <button type="button" class="btn btn-secondary btn-sm" @click="editor = { source: prompt }">{{ t('common.edit') }}</button>
              <button type="button" class="btn btn-secondary btn-sm" @click="editor = { source: prompt, copy: true }">{{ t('admin.iqTests.copy') }}</button>
              <button type="button" class="btn btn-secondary btn-sm" :disabled="promptBusy === prompt.id" @click="togglePrompt(prompt)">{{ t(prompt.enabled ? 'admin.iqTests.disablePrompt' : 'admin.iqTests.enablePrompt') }}</button>
              <button type="button" class="btn btn-secondary btn-sm text-red-700 dark:text-red-400" @click="pendingDelete = { type: 'prompt', id: prompt.id }">{{ t('common.delete') }}</button>
            </div>
          </li>
        </ul>
      </section>
    </div>

    <BaseDialog :show="settingsOpen" :title="t('admin.iqTests.settings')" :close-on-escape="!savingSettings" :show-close-button="!savingSettings" @close="settingsOpen = false">
      <p v-if="settingsLoading" role="status">{{ t('common.loading') }}</p>
      <p v-if="settingsError" class="text-sm text-red-700 dark:text-red-400" role="alert">{{ settingsError }}</p>
      <form v-if="settings && !settingsLoading" id="iq-settings-form" class="space-y-3" @submit.prevent="saveSettings">
        <label class="flex items-center gap-2"><input v-model="settings.iq_test_enabled" type="checkbox" />{{ t('admin.iqTests.featureEnabled') }}</label>
        <label class="flex items-center gap-2"><input v-model="settings.iq_test_public_enabled" type="checkbox" />{{ t('admin.iqTests.publicEnabled') }}</label>
        <label class="flex items-center gap-2"><input v-model="settings.iq_test_public_require_auth" type="checkbox" />{{ t('admin.iqTests.publicRequireAuth') }}</label>
        <p class="text-sm text-gray-600 dark:text-gray-400">{{ t('admin.iqTests.settingsHint') }}</p>
        <IQNotificationEmails v-model="settings.iq_test_notify_emails" :smtp="settings.iq_test_smtp_ready" />
        <fieldset class="space-y-3 rounded-lg border border-gray-200 p-3 dark:border-dark-600">
          <legend class="px-1 text-sm font-semibold">{{ t('admin.iqTests.judgePanel') }}</legend>
          <label class="flex items-center gap-2"><input v-model="settings.iq_test_judge_enabled" type="checkbox" />{{ t('admin.iqTests.judgeEnabled') }}</label>
          <div>
            <label class="input-label" for="iq-judge-account">{{ t('admin.iqTests.judgeAccount') }}</label>
            <Select id="iq-judge-account" :model-value="settings.iq_test_judge_account_id || null" :options="judgeAccountOptions"
              :aria-label="t('admin.iqTests.judgeAccount')" :placeholder="t('admin.iqTests.selectJudgeAccount')"
              :search-placeholder="t('admin.iqTests.searchJudgeAccounts')" :empty-text="t('admin.iqTests.noJudgeAccounts')"
              :loading="loadingJudgeAccounts" searchable remote clearable @update:model-value="selectJudgeAccount" @search="loadJudgeAccounts" />
            <p v-if="judgeAccountsError" role="alert" class="mt-1 text-sm text-red-700 dark:text-red-400">{{ judgeAccountsError }}</p>
          </div>
          <label class="block"><span class="input-label">{{ t('admin.iqTests.judgeModel') }}</span>
            <input v-model.trim="settings.iq_test_judge_model_id" class="input" maxlength="240" :required="settings.iq_test_judge_enabled" />
          </label>
          <div class="grid gap-3 sm:grid-cols-2">
            <label><span class="input-label">{{ t('admin.iqTests.judgeTimeout') }}</span>
              <input v-model.number="settings.iq_test_judge_timeout_seconds" type="number" min="15" max="180" class="input" required />
            </label>
            <label><span class="input-label">{{ t('admin.iqTests.reasoningEffort') }}</span>
              <select v-model="settings.iq_test_judge_reasoning_effort" class="input">
                <option value="">{{ t('admin.iqTests.providerDefault') }}</option>
                <option v-for="effort in reasoningEfforts" :key="effort" :value="effort">{{ t('admin.iqTests.efforts.' + effort) }}</option>
              </select>
            </label>
          </div>
        </fieldset>
      </form>
      <template #footer>
        <button v-if="settings" form="iq-settings-form" type="submit" class="btn btn-primary" :disabled="settingsLoading || savingSettings">{{ t('common.save') }}</button>
      </template>
    </BaseDialog>

    <BaseDialog :show="Boolean(detail)" :title="t('admin.iqTests.details')" width="wide" placement="right" @close="detail = undefined">
      <div v-if="detail" class="space-y-4">
        <div class="flex flex-wrap gap-3 text-sm text-gray-600 dark:text-gray-400">
          <span>{{ targetLabel(detail) }}</span>
          <span v-if="detail.account_name && detail.target_type === 'group'">{{ detail.account_name }}</span>
          <span v-if="detail.resolved_model && detail.resolved_model !== detail.requested_model">{{ t('admin.iqTests.resolvedModel') }}: {{ detail.resolved_model }}</span>
          <span>{{ detail.prompt_snapshot?.name }}</span>
        </div>
        <IQRunResult :run="detail" @judge-updated="updateRunEvaluation" />
        <IQRunReview :run="detail" :prompt-allows-public="detail.trigger_source !== 'iq_recovery' && Boolean(prompts.find(prompt => prompt.id === detail?.prompt_id)?.allow_public)" @saved="updateDetail" />
      </div>
    </BaseDialog>

    <BaseDialog :show="Boolean(comparison.length)" :title="t('admin.iqTests.compareTitle')" width="full" placement="right" @close="comparison = []">
      <div class="grid gap-3 sm:grid-cols-2" :class="{ 'xl:grid-cols-4': comparison.length >= 3 }">
        <article v-for="run in comparison" :key="run.id" class="min-w-0 rounded-lg border border-gray-200 p-3 dark:border-dark-700">
          <p class="mb-2 text-xs text-gray-600 dark:text-gray-400">{{ targetLabel(run) }} · {{ run.prompt_snapshot?.name }}</p>
          <IQRunResult :run="run" @judge-updated="updateRunEvaluation" />
        </article>
      </div>
    </BaseDialog>

    <IQPromptEditor v-if="editor" :source="editor.source" :copy="editor.copy" @close="editor = undefined" @saved="promptSaved" />
    <ConfirmDialog :show="Boolean(pendingDelete)" :title="t('common.delete')" :message="t('admin.iqTests.confirmDelete')" danger
      @cancel="pendingDelete = undefined" @confirm="remove" />
  </AppLayout>
</template>

<script setup lang="ts">
import { useDocumentVisibility, useIntervalFn } from '@vueuse/core'
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { accountsAPI } from '@/api/admin/accounts'
import { iqJudgeIsActive, iqTestsAPI, reasoningEfforts, statuses, verdicts, type IQGroupOverviewItem, type IQRun, type IQRunFilters, type IQPrompt, type IQSettings } from '@/api/admin/iqTests'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Select from '@/components/common/Select.vue'
import IQGroupOverview from '@/components/admin/iqTest/IQGroupOverview.vue'
import IQPromptEditor from '@/components/admin/iqTest/IQPromptEditor.vue'
import IQRunResult from '@/components/admin/iqTest/IQRunResult.vue'
import IQRunReview from '@/components/admin/iqTest/IQRunReview.vue'
import IQScheduleList from '@/components/admin/iqTest/IQScheduleList.vue'
import IQNotificationEmails from '@/components/admin/iqTest/IQNotificationEmails.vue'
import IQQuarantines from '@/components/admin/iqTest/IQQuarantines.vue'
import IQVerdictBadge from '@/components/admin/iqTest/IQVerdictBadge.vue'

const { t, d, n } = useI18n()
const app = useAppStore()
const route = useRoute()
const tabs = ['records', 'bank', 'schedules', 'quarantines'] as const
const selectedTab = ref<typeof tabs[number]>('records')
const quarantineAccountId = computed(() => {
  const id = Number(route.query.account_id)
  return Number.isSafeInteger(id) && id > 0 ? id : undefined
})
const scheduleGroupId = computed(() => {
  const groupID = Number(route.query.group_id)
  return Number.isSafeInteger(groupID) && groupID > 0 ? groupID : undefined
})
watch(() => [route.query.tab, route.query.group_id, route.query.account_id], ([tab]) => {
  selectedTab.value = tabs.find(value => value === tab) ?? 'records'
}, { immediate: true })
const draft = reactive<IQRunFilters>({})
let filters: IQRunFilters = {}
const page = ref(1)
const pageSize = 20
const total = ref(0)
const runs = ref<IQRun[]>([])
const overview = ref<IQGroupOverviewItem[]>([])
const prompts = ref<IQPrompt[]>([])
const settings = ref<IQSettings>()
const detail = ref<IQRun>()
const comparison = ref<IQRun[]>([])
const selection = ref<number[]>([])
const editor = ref<{ source?: IQPrompt; copy?: boolean }>()
const pendingDelete = ref<{ type: 'prompt' | 'run'; id: number }>()
const promptBusy = ref<number>()
const loadingRuns = ref(false)
const loadingPrompts = ref(false)
const loadingDetail = ref(false)
const comparing = ref(false)
const savingSettings = ref(false)
const settingsOpen = ref(false)
const settingsLoading = ref(false)
const loadingOverview = ref(false)
const loadingJudgeAccounts = ref(false)
const overviewError = ref('')
const judgeAccountsError = ref('')
const runsError = ref('')
const promptsError = ref('')
const settingsError = ref('')
const judgeAccounts = ref<{ id: number; name: string }[]>([])
const selectedJudgeAccount = ref<{ id: number; name: string }>()
const judgeAccountOptions = computed(() => {
  const options = judgeAccounts.value.map(({ id, name }) => ({ value: id, label: `${name} (#${id})` }))
  const id = settings.value?.iq_test_judge_account_id
  if (id && !options.some(option => option.value === id)) {
    const current = selectedJudgeAccount.value
    options.unshift({ value: id, label: current?.id === id ? `${current.name} (#${id})` : t('admin.iqTests.accountTarget', { id }) })
  }
  return options
})
const visibility = useDocumentVisibility()
let runRequest: AbortController | undefined
let overviewRequest: AbortController | undefined
let accountRequest: AbortController | undefined
let deleting = false
const { pause: stopRefresh, resume: startRefresh } = useIntervalFn(() => {
  if (!runRequest) void loadRuns(page.value, true)
}, 4000, { immediate: false })

watch(() => route.query.run_id, value => {
  const id = Number(value)
  if (Number.isSafeInteger(id) && id > 0) void openDetail(id)
}, { immediate: true })

onMounted(() => {
  if (selectedTab.value === 'records') {
    void loadRuns()
    void loadOverview()
  }
  void loadPrompts()
})
onBeforeUnmount(() => {
  stopRefresh()
  runRequest?.abort()
  overviewRequest?.abort()
  accountRequest?.abort()
})
watch(selectedTab, tab => {
  if (tab === 'records') {
    if (!runRequest) void loadRuns(page.value)
    void loadOverview()
    return
  }
  runRequest?.abort()
  runRequest = undefined
  loadingRuns.value = false
  overviewRequest?.abort()
  overviewRequest = undefined
  loadingOverview.value = false
})
watch(() => selectedTab.value === 'records' && visibility.value !== 'hidden' && runs.value.some(runNeedsRefresh), active => {
  if (active) startRefresh()
  else stopRefresh()
})
watch(settingsOpen, open => {
  if (!open) accountRequest?.abort()
})

function runNeedsRefresh(run: IQRun) {
  return run.status === 'running' || iqJudgeIsActive(run.judge_status)
}

function message(err: unknown, key: string) {
  if (err && typeof err === 'object' && 'status' in err && err.status === 403) return t('admin.iqTests.forbidden')
  return extractApiErrorMessage(err, t(key))
}

function targetLabel(run: IQRun) {
  return run.target_type === 'group'
    ? t('admin.iqTests.groupTarget', { id: run.group_id ?? '–' })
    : run.account_name || t('admin.iqTests.accountTarget', { id: run.account_id ?? '–' })
}

async function loadRuns(requestedPage = 1, background = false) {
  runRequest?.abort()
  const controller = new AbortController()
  runRequest = controller
  if (!background) {
    loadingRuns.value = true
    runsError.value = ''
  }
  try {
    const data = await iqTestsAPI.listRuns({ ...filters, page: requestedPage, page_size: pageSize }, controller.signal)
    if (controller.signal.aborted) return
    if (background && runs.value.some(run => {
      if (run.target_type !== 'group' || !runNeedsRefresh(run)) return false
      const updated = data.items.find(item => item.id === run.id)
      return !updated || updated.auto_score !== run.auto_score || updated.judge_status !== run.judge_status || updated.status !== run.status
    })) void loadOverview(true)
    runs.value = data.items
    if (detail.value?.status === 'running') {
      const updated = data.items.find(run => run.id === detail.value?.id)
      if (updated && updated.status !== 'running') detail.value = updated
    }
    runsError.value = ''
    page.value = data.page || requestedPage
    total.value = data.total
    if (!data.items.length && requestedPage > 1 && data.total > 0) {
      await loadRuns(Math.ceil(data.total / pageSize), background)
    }
  } catch (err) {
    if (!background && !controller.signal.aborted) runsError.value = message(err, 'admin.iqTests.loadError')
  } finally {
    if (runRequest === controller) {
      runRequest = undefined
      loadingRuns.value = false
    }
  }
}

async function loadOverview(background = false) {
  if (selectedTab.value !== 'records') return
  overviewRequest?.abort()
  const controller = new AbortController()
  overviewRequest = controller
  if (!background) {
    loadingOverview.value = true
    overviewError.value = ''
  }
  try {
    const items = await iqTestsAPI.getOverview(controller.signal)
    if (controller.signal.aborted) return
    overview.value = items
    overviewError.value = ''
  } catch (err) {
    if (!background && !controller.signal.aborted) overviewError.value = message(err, 'admin.iqTests.overviewError')
  } finally {
    if (overviewRequest === controller) {
      overviewRequest = undefined
      loadingOverview.value = false
    }
  }
}

function filterOverview(item: IQGroupOverviewItem) {
  clearDraft()
  draft.group_id = item.group_id
  draft.model = item.requested_model
  draft.prompt_id = item.prompt_id ?? undefined
  applyFilters()
}

function applyFilters() {
  filters = Object.fromEntries(Object.entries(draft).filter(([, value]) => value !== '' && value != null))
  selection.value = []
  void loadRuns()
}

function resetFilters() {
  clearDraft()
  applyFilters()
}

function clearDraft() {
  for (const key of Object.keys(draft) as (keyof IQRunFilters)[]) delete draft[key]
}

function openQuarantineHistory(id: number) {
  clearDraft()
  draft.quarantine_id = id
  selectedTab.value = 'records'
  applyFilters()
}

function openScheduleHistory(scheduleId: number) {
  clearDraft()
  draft.schedule_id = scheduleId
  selectedTab.value = 'records'
  applyFilters()
}

async function loadPrompts() {
  loadingPrompts.value = true
  promptsError.value = ''
  try {
    prompts.value = await iqTestsAPI.listPrompts()
  } catch (err) {
    promptsError.value = message(err, 'admin.iqTests.loadError')
  } finally {
    loadingPrompts.value = false
  }
}

async function openSettings() {
  if (settingsLoading.value) return
  settingsOpen.value = true
  settingsLoading.value = true
  settings.value = undefined
  settingsError.value = ''
  judgeAccounts.value = []
  selectedJudgeAccount.value = undefined
  judgeAccountsError.value = ''
  try {
    const saved = await iqTestsAPI.getSettings()
    if (!settingsOpen.value) return
    settings.value = {
      ...saved,
      iq_test_judge_enabled: saved.iq_test_judge_enabled ?? false,
      iq_test_judge_account_id: saved.iq_test_judge_account_id ?? 0,
      iq_test_judge_model_id: saved.iq_test_judge_model_id ?? '',
      iq_test_judge_timeout_seconds: saved.iq_test_judge_timeout_seconds ?? 60,
      iq_test_judge_reasoning_effort: saved.iq_test_judge_reasoning_effort ?? ''
    }
    void loadJudgeAccounts()
    const savedAccount = settings.value.iq_test_judge_account_id
    if (savedAccount) {
      void accountsAPI.getById(savedAccount).then(({ id, name }) => {
        if (settingsOpen.value && settings.value?.iq_test_judge_account_id === id) selectedJudgeAccount.value = { id, name }
      }).catch(() => undefined)
    }
  } catch (err) {
    settingsError.value = message(err, 'admin.iqTests.loadError')
  } finally {
    settingsLoading.value = false
  }
}

async function loadJudgeAccounts(search = '') {
  accountRequest?.abort()
  const controller = new AbortController()
  accountRequest = controller
  loadingJudgeAccounts.value = true
  judgeAccountsError.value = ''
  try {
    const data = await accountsAPI.list(1, 50, { lite: 'true', search }, { signal: controller.signal })
    if (controller.signal.aborted) return
    judgeAccounts.value = (data.items ?? []).map(({ id, name }) => ({ id, name }))
  } catch (err) {
    if (!controller.signal.aborted) {
      judgeAccounts.value = []
      judgeAccountsError.value = message(err, 'admin.iqTests.judgeAccountsError')
    }
  } finally {
    if (accountRequest === controller) {
      accountRequest = undefined
      loadingJudgeAccounts.value = false
    }
  }
}

function selectJudgeAccount(value: string | number | boolean | null) {
  const id = typeof value === 'number' ? value : 0
  if (!settings.value || id === settings.value.iq_test_judge_account_id) return
  settings.value.iq_test_judge_account_id = id
  selectedJudgeAccount.value = judgeAccounts.value.find(account => account.id === id)
}

async function saveSettings() {
  if (!settings.value || savingSettings.value) return
  if (settings.value.iq_test_judge_enabled && !settings.value.iq_test_judge_account_id) {
    settingsError.value = t('admin.iqTests.selectJudgeAccount')
    return
  }
  savingSettings.value = true
  settingsError.value = ''
  try {
    await iqTestsAPI.updateSettings(settings.value)
    settingsOpen.value = false
    app.showSuccess(t('admin.iqTests.saved'))
    void loadRuns(page.value)
    void loadOverview()
    void loadPrompts()
  } catch (err) {
    settingsError.value = message(err, 'admin.iqTests.saveError')
  } finally {
    savingSettings.value = false
  }
}

async function openDetail(id: number) {
  if (loadingDetail.value) return
  loadingDetail.value = true
  try {
    detail.value = await iqTestsAPI.getRun(id)
  } catch (err) {
    app.showError(message(err, 'admin.iqTests.loadError'))
  } finally {
    loadingDetail.value = false
  }
}

function updateDetail(run: IQRun) {
  detail.value = run
  void loadRuns(page.value)
  if (run.target_type === 'group') void loadOverview(true)
}

function updateRunEvaluation(run: IQRun) {
  runs.value = runs.value.map(item => item.id === run.id ? run : item)
  if (!runNeedsRefresh(run)) {
    void loadRuns(page.value, true)
    if (run.target_type === 'group') void loadOverview(true)
  }
}

async function compare() {
  if (comparing.value || selection.value.length < 2 || selection.value.length > 4) return
  comparing.value = true
  try {
    comparison.value = await Promise.all(selection.value.map(id => iqTestsAPI.getRun(id)))
  } catch (err) {
    app.showError(message(err, 'admin.iqTests.loadError'))
  } finally {
    comparing.value = false
  }
}

function promptSaved() {
  editor.value = undefined
  void loadPrompts()
}

async function togglePrompt(prompt: IQPrompt) {
  if (promptBusy.value != null) return
  promptBusy.value = prompt.id
  try {
    const { id, is_builtin: _builtIn, ...input } = prompt
    await iqTestsAPI.savePrompt({ ...input, enabled: !prompt.enabled }, id)
    await loadPrompts()
  } catch (err) {
    app.showError(message(err, 'admin.iqTests.saveError'))
  } finally {
    promptBusy.value = undefined
  }
}

async function remove() {
  if (!pendingDelete.value || deleting) return
  deleting = true
  const item = pendingDelete.value
  pendingDelete.value = undefined
  try {
    if (item.type === 'prompt') {
      await iqTestsAPI.deletePrompt(item.id)
      await loadPrompts()
    } else {
      await iqTestsAPI.deleteRun(item.id)
      selection.value = selection.value.filter(id => id !== item.id)
      await loadRuns(page.value)
      void loadOverview()
    }
  } catch (err) {
    app.showError(message(err, 'admin.iqTests.deleteError'))
  } finally {
    deleting = false
  }
}
</script>
