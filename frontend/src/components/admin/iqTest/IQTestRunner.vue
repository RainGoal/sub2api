<template>
  <BaseDialog :show="show" :title="t('admin.iqTests.title') + ' · ' + target.name" :width="isBatch ? 'full' : 'wide'" @close="emit('close')">
    <div class="space-y-4">
      <div v-if="groupModes && target.type === 'group'" class="flex flex-wrap items-center justify-between gap-3">
        <div v-if="enabled" role="group" :aria-label="t('admin.iqTests.groupMode')" class="inline-flex max-w-full flex-wrap gap-1 rounded-lg bg-gray-100 p-1 dark:bg-dark-800">
          <button v-for="mode in groupRunModes" :key="mode" type="button" class="rounded-md px-3 py-1.5 text-sm font-medium"
            :class="groupMode === mode ? 'bg-white text-primary-700 shadow-sm dark:bg-dark-600 dark:text-primary-300' : 'text-gray-600 dark:text-gray-300'"
            :aria-pressed="groupMode === mode" :disabled="running" @click="groupMode = mode">
            {{ t(mode === 'single' ? 'admin.iqTests.groupSingle' : 'admin.iqTests.groupBatch') }}
          </button>
        </div>
        <RouterLink v-if="!running" :to="{ name: 'AdminIQTests', query: { tab: 'schedules', group_id: String(target.id) } }"
          class="btn btn-secondary btn-sm gap-1.5" @click="emit('close')">
          <Icon name="calendar" size="sm" />
          {{ t('admin.iqTests.configureGroupSchedule') }}
        </RouterLink>
      </div>
      <p v-if="loading" class="text-sm text-gray-500" role="status">{{ t('common.loading') }}</p>
      <p v-if="error" class="break-words text-sm text-red-700 dark:text-red-400" role="alert">{{ error }}</p>
      <div v-if="loaded && !enabled" class="rounded-lg border border-gray-200 p-3 text-sm dark:border-dark-600">
        {{ t('admin.iqTests.disabled') }}
        <RouterLink to="/admin/iq-tests" class="font-medium text-primary-700 dark:text-primary-300" @click="emit('close')">{{ t('admin.iqTests.settings') }}</RouterLink>
      </div>
      <form v-if="enabled" class="space-y-3" @submit.prevent="run">
        <div class="grid gap-3 sm:grid-cols-2">
          <label>
            <span class="input-label">{{ t('admin.iqTests.prompt') }}</span>
            <select v-model="promptId" class="input" :disabled="running">
              <option value="">{{ t('admin.iqTests.customPrompt') }}</option>
              <option v-for="prompt in prompts" :key="prompt.id" :value="prompt.id">{{ prompt.name }}</option>
            </select>
          </label>
          <label>
            <span class="input-label">{{ t('admin.iqTests.model') }}</span>
            <input v-if="manualGroupModel" v-model.trim="modelId" class="input" maxlength="240" :disabled="running" required />
            <select v-else v-model="modelId" class="input" :disabled="running || models.length === 0" required>
              <option disabled value="">{{ t('admin.iqTests.selectModel') }}</option>
              <option v-for="model in models" :key="model.id" :value="model.id">{{ model.label }}</option>
            </select>
          </label>
        </div>
        <p v-if="models.length === 0 && !manualGroupModel" class="text-sm text-gray-500 dark:text-gray-400">{{ t('admin.iqTests.noModels') }}</p>
        <template v-if="promptId === ''">
          <label class="block">
            <span class="input-label">{{ t('admin.iqTests.customPrompt') }}</span>
            <textarea v-model="customPrompt" class="input" rows="4" maxlength="32768" required :disabled="running"></textarea>
          </label>
          <label class="block max-w-xs">
            <span class="input-label">{{ t('admin.iqTests.renderMode') }}</span>
            <select v-model="renderMode" class="input" :disabled="running">
              <option v-for="mode in renderModes" :key="mode" :value="mode">{{ t('admin.iqTests.modes.' + mode) }}</option>
            </select>
          </label>
        </template>
        <div class="grid gap-3 sm:grid-cols-3">
          <label>
            <span class="input-label">{{ t('admin.iqTests.reasoningEffort') }}</span>
            <select v-model="reasoningEffort" name="reasoning_effort" class="input" :disabled="running">
              <option value="">{{ t('admin.iqTests.promptDefault') }}</option>
              <option v-for="effort in runReasoningEfforts" :key="effort" :value="effort">{{ t('admin.iqTests.efforts.' + effort) }}</option>
            </select>
          </label>
          <label>
            <span class="input-label">{{ t('admin.iqTests.maxTokens') }}</span>
            <input v-model.number="maxTokens" name="max_tokens" type="number" min="1" max="32768" class="input"
              :placeholder="t('admin.iqTests.promptDefault')" :disabled="running" />
          </label>
          <label>
            <span class="input-label">{{ t('admin.iqTests.timeout') }}</span>
            <input v-model.number="timeoutSeconds" name="timeout_seconds" type="number" min="1" max="600" class="input"
              :placeholder="t('admin.iqTests.promptDefault')" :disabled="running" />
          </label>
        </div>
        <fieldset v-if="isBatch" class="space-y-3" :disabled="running">
          <label class="block max-w-xs">
            <span class="input-label">{{ t('admin.iqTests.batchSelection') }}</span>
            <select v-model="batchSelection" class="input">
              <option value="automatic">{{ t('admin.iqTests.batchAutomatic') }}</option>
              <option value="manual">{{ t('admin.iqTests.batchManual') }}</option>
            </select>
          </label>
          <label v-if="batchSelection === 'automatic'" class="block max-w-xs">
            <span class="input-label">{{ t('admin.iqTests.batchTopN') }}</span>
            <select v-model="topN" class="input">
              <option v-for="count in [2, 3, 4, 5, 6]" :key="count" :value="count">{{ count }}</option>
            </select>
          </label>
          <IQBatchAccountPicker v-else v-model="batchAccounts" :group-id="target.id" />
        </fieldset>
        <button class="btn btn-primary" type="submit" :disabled="running || !modelId || (promptId === '' && !customPrompt.trim()) || !batchReady">
          {{ t(running ? 'admin.iqTests.statuses.running' : 'admin.iqTests.run') }}
        </button>
      </form>
      <div v-if="backgroundRunId || backgroundBatchId" class="space-y-1 rounded-lg bg-primary-50 p-3 text-sm text-primary-800 dark:bg-primary-950/40 dark:text-primary-200" role="status">
        <p v-if="streamDisconnected">{{ t('admin.iqTests.liveDisconnected', { id: backgroundRunId }) }}</p>
        <p v-else>{{ backgroundBatchId ? t('admin.iqTests.backgroundBatch', { id: backgroundBatchId }) : t('admin.iqTests.backgroundRun', { id: backgroundRunId }) }}</p>
        <RouterLink :to="{ name: 'AdminIQTests' }"
          class="font-medium underline" @click="emit('close')">{{ t('admin.iqTests.viewRecords') }}</RouterLink>
      </div>
      <section v-if="running && !isBatch" class="space-y-2">
        <h4 class="text-sm font-semibold">{{ t('admin.iqTests.liveOutput') }}</h4>
        <p v-if="retrying" class="text-sm text-amber-700 dark:text-amber-400" role="status">{{ t('admin.iqTests.retrying') }}</p>
        <pre v-if="streamedText" class="max-h-64 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-800">{{ streamedText }}</pre>
        <details v-if="thinkingText" class="text-sm">
          <summary>{{ t('admin.iqTests.thinking') }}</summary>
          <pre class="max-h-52 overflow-auto whitespace-pre-wrap break-words text-xs">{{ thinkingText }}</pre>
        </details>
      </section>
      <template v-if="result && !isBatch">
        <IQRunResult :run="result" />
        <IQRunReview :run="result" :prompt-allows-public="prompts.find(item => item.id === result?.prompt_id)?.allow_public" @saved="result = $event" />
      </template>
      <section v-if="isBatch && batchRuns.length" class="space-y-2">
        <h4 class="text-sm font-semibold">{{ t('admin.iqTests.batchResults') }}</h4>
        <div class="grid gap-3 sm:grid-cols-2" :class="{ 'xl:grid-cols-3': batchRuns.length >= 3 }">
          <article v-for="item in batchRuns" :key="item.run.id" class="min-w-0 space-y-2 rounded-lg border border-gray-200 p-3 dark:border-dark-600">
            <h5 class="break-words text-sm font-semibold">{{ item.accountLabel }}</h5>
            <p v-if="item.run.status === 'running'" class="flex items-center gap-2 text-sm text-primary-700 dark:text-primary-300" role="status">
              <span class="h-2 w-2 animate-pulse rounded-full bg-current" aria-hidden="true"></span>
              {{ t('admin.iqTests.statuses.running') }}
            </p>
            <IQRunResult v-else :run="item.run" />
          </article>
        </div>
      </section>
      <section v-if="enabled && target.type === 'account'" class="border-t border-gray-200 pt-3 dark:border-dark-700">
        <h4 class="mb-2 text-sm font-semibold">{{ t('admin.iqTests.recentRuns') }}</h4>
        <p v-if="recentError" class="text-sm text-red-700 dark:text-red-400" role="alert">{{ recentError }}</p>
        <p v-else-if="recent.length === 0" class="text-sm text-gray-500">{{ t('admin.iqTests.noRuns') }}</p>
        <ul v-else class="divide-y divide-gray-100 dark:divide-dark-700">
          <li v-for="item in recent" :key="item.id">
            <button type="button" class="flex w-full flex-wrap justify-between gap-2 py-2 text-left text-sm hover:text-primary-600" :disabled="running || openingRun" @click="openRun(item.id)">
              <span>#{{ item.id }} · {{ item.requested_model }}</span>
              <span>{{ t('admin.iqTests.statuses.' + item.status) }}</span>
            </button>
          </li>
        </ul>
      </section>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { useIntervalFn } from '@vueuse/core'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { iqTestsAPI, reasoningEfforts, renderModes, type IQGroupBatchRequest, type IQPrompt, type IQReasoningEffort, type IQRenderMode, type IQRun, type IQRunRequest, type IQTargetType } from '@/api/admin/iqTests'
import type { GroupPlatform } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import IQBatchAccountPicker from './IQBatchAccountPicker.vue'
import IQRunResult from './IQRunResult.vue'
import IQRunReview from './IQRunReview.vue'

const props = defineProps<{
  show: boolean
  target: { id: number; name: string; type: IQTargetType; platform?: GroupPlatform }
  groupModes?: boolean
}>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const loaded = ref(false)
const loading = ref(false)
const enabled = ref(false)
const running = ref(false)
const openingRun = ref(false)
const error = ref('')
const recentError = ref('')
const recent = ref<IQRun[]>([])
const result = ref<IQRun>()
const prompts = ref<IQPrompt[]>([])
const models = ref<{ id: string; label: string }[]>([])
const manualGroupModel = ref(false)
const modelId = ref('')
const promptId = ref<number | ''>('')
const customPrompt = ref('')
const renderMode = ref<IQRenderMode>('text')
const runReasoningEfforts = reasoningEfforts.filter(effort => effort !== 'minimal')
const reasoningEffort = ref<IQReasoningEffort | ''>('')
const maxTokens = ref<number | ''>('')
const timeoutSeconds = ref<number | ''>('')
const streamedText = ref('')
const thinkingText = ref('')
const retrying = ref(false)
const streamDisconnected = ref(false)
const backgroundRunId = ref<number>()
const backgroundBatchId = ref('')
const groupRunModes = ['single', 'batch'] as const
const groupMode = ref<typeof groupRunModes[number]>('single')
const isBatch = computed(() => props.groupModes && props.target.type === 'group' && groupMode.value === 'batch')
const batchSelection = ref<'automatic' | 'manual'>('automatic')
const topN = ref(3)
const batchAccounts = ref<{ id: number; name: string }[]>([])
const batchReady = computed(() => !isBatch.value || batchSelection.value === 'automatic' ||
  (batchAccounts.value.length >= 2 && batchAccounts.value.length <= 6))
const batchResults = ref<IQRun[]>([])
const batchRuns = computed(() => batchResults.value.map(run => ({
  run,
  accountLabel: run.account_name || batchAccounts.value.find(account => account.id === run.account_id)?.name ||
    t('admin.iqTests.accountTarget', { id: run.account_id ?? '–' })
})))
let generation = 0
let runController: AbortController | undefined
let pollingBatch = false
const { pause: stopBatchPolling, resume: startBatchPolling } = useIntervalFn(pollBatch, 2500, { immediate: false })

function message(err: unknown, key: string) {
  if (err && typeof err === 'object' && 'status' in err && err.status === 403) {
    return t('admin.iqTests.forbidden')
  }
  return extractApiErrorMessage(err, t(key))
}

watch(() => [props.show, props.target.id, props.target.type] as const, async ([show, id, type]) => {
  const requestGeneration = ++generation
  stopWatchingRun()
  openingRun.value = false
  if (!show) return
  loaded.value = false
  loading.value = true
  enabled.value = false
  error.value = ''
  recentError.value = ''
  recent.value = []
  result.value = undefined
  groupMode.value = 'single'
  batchSelection.value = 'automatic'
  topN.value = 3
  batchAccounts.value = []
  batchResults.value = []
  prompts.value = []
  models.value = []
  manualGroupModel.value = false
  modelId.value = ''
  promptId.value = ''
  customPrompt.value = ''
  renderMode.value = 'text'
  reasoningEffort.value = ''
  maxTokens.value = ''
  timeoutSeconds.value = ''

  try {
    const settings = await iqTestsAPI.getSettings()
    if (requestGeneration !== generation) return
    loaded.value = true
    if (!settings.iq_test_enabled) return
    const [availablePrompts, availableModels] = await Promise.all([
      iqTestsAPI.listPrompts(),
      type === 'account'
        ? adminAPI.accounts.getAvailableModels(id).then(items => items.map(item => ({ id: item.id, label: item.display_name || item.id })))
        : adminAPI.groups.getModelAllowlistCandidates(id, props.target.platform)
          .then(items => items.map(item => ({ id: item, label: item })))
          .catch((err: unknown) => {
            if (err && typeof err === 'object' && 'reason' in err && err.reason === 'SIMPLE_MODE_OPERATION_UNSUPPORTED') return []
            throw err
          })
    ])
    if (requestGeneration !== generation) return
    prompts.value = availablePrompts.filter(prompt => prompt.enabled)
    models.value = Array.from(new Map(availableModels.map(model => [model.id, model])).values())
    manualGroupModel.value = type === 'group' && models.value.length === 0
    modelId.value = models.value[0]?.id ?? ''
    promptId.value = prompts.value[0]?.id ?? ''
    enabled.value = true
    if (type === 'account') await loadRecent(requestGeneration, id)
  } catch (err) {
    if (requestGeneration === generation) error.value = message(err, 'admin.iqTests.loadError')
  } finally {
    if (requestGeneration === generation) loading.value = false
  }
}, { immediate: true })

onBeforeUnmount(() => {
  generation++
  stopWatchingRun()
})

function stopWatchingRun() {
  stopBatchPolling()
  runController?.abort()
  runController = undefined
  pollingBatch = false
  running.value = false
  backgroundRunId.value = undefined
  backgroundBatchId.value = ''
  streamDisconnected.value = false
}

async function pollBatch() {
  const controller = runController
  if (!controller || pollingBatch || !backgroundBatchId.value) return
  pollingBatch = true
  try {
    const runs = await iqTestsAPI.getBatchRuns(backgroundBatchId.value, controller.signal)
    if (controller.signal.aborted) return
    batchResults.value = runs
    error.value = ''
    if (runs.every(run => run.status !== 'running')) stopWatchingRun()
  } catch (err) {
    if (controller.signal.aborted) return
    error.value = message(err, 'admin.iqTests.loadError')
    if (err && typeof err === 'object' && 'status' in err && err.status === 404) {
      batchResults.value = []
      stopWatchingRun()
    }
  } finally {
    if (!controller.signal.aborted) pollingBatch = false
  }
}

async function loadRecent(requestGeneration: number, id: number) {
  recentError.value = ''
  try {
    const page = await iqTestsAPI.listRuns({ account_id: id, page: 1, page_size: 5 })
    if (requestGeneration === generation) recent.value = page.items
  } catch (err) {
    if (requestGeneration === generation) recentError.value = message(err, 'admin.iqTests.loadError')
  }
}

async function openRun(id: number) {
  if (openingRun.value || running.value) return
  const requestGeneration = generation
  openingRun.value = true
  recentError.value = ''
  try {
    const details = await iqTestsAPI.getRun(id)
    if (requestGeneration === generation) result.value = details
  } catch (err) {
    if (requestGeneration === generation) recentError.value = message(err, 'admin.iqTests.loadError')
  } finally {
    if (requestGeneration === generation) openingRun.value = false
  }
}

async function run() {
  if (!enabled.value || running.value || openingRun.value || !modelId.value || !batchReady.value) return
  const request: IQRunRequest = { model_id: modelId.value }
  if (reasoningEffort.value) request.reasoning_effort = reasoningEffort.value
  if (maxTokens.value !== '') request.max_tokens = maxTokens.value
  if (timeoutSeconds.value !== '') request.timeout_seconds = timeoutSeconds.value
  if (promptId.value !== '') request.prompt_id = promptId.value
  else {
    request.custom_prompt = customPrompt.value.trim()
    request.render_mode = renderMode.value
    if (!request.custom_prompt) return
  }

  const requestGeneration = generation
  const { id, type } = props.target
  const controller = new AbortController()
  backgroundRunId.value = undefined
  streamDisconnected.value = false
  runController = controller
  running.value = true
  result.value = undefined
  error.value = ''
  streamedText.value = ''
  thinkingText.value = ''
  retrying.value = false
  try {
    if (isBatch.value) {
      const batchRequest: IQGroupBatchRequest = batchSelection.value === 'automatic'
        ? { ...request, top_n: topN.value }
        : { ...request, account_ids: batchAccounts.value.map(account => account.id) }
      batchResults.value = []
      const batch = await iqTestsAPI.runGroupBatch(id, batchRequest, controller.signal)
      if (requestGeneration !== generation) return
      batchResults.value = batch.runs
      if (batch.runs.some(run => run.status === 'running')) {
        backgroundBatchId.value = batch.batch_id
        startBatchPolling()
      }
      return
    }
    const stream = type === 'account' ? iqTestsAPI.runAccount : iqTestsAPI.runGroup
    const completed = await stream(id, request, event => {
      if (requestGeneration !== generation) return
      if (event.type === 'start') backgroundRunId.value = event.run_id ?? event.run?.id
      if (event.type === 'error' && !event.run) backgroundRunId.value = undefined
      if (event.type === 'retry') {
        streamedText.value = ''
        thinkingText.value = ''
        retrying.value = true
      }
      if (event.type === 'content' || event.type === 'thinking') {
        retrying.value = false
        if (event.type === 'content') streamedText.value = (streamedText.value + (event.text ?? '')).slice(0, 256 * 1024)
        else thinkingText.value = (thinkingText.value + (event.text ?? '')).slice(0, 256 * 1024)
      }
    }, controller.signal)
    if (requestGeneration !== generation) return
    result.value = completed
    if (type === 'account') await loadRecent(requestGeneration, id)
  } catch (err) {
    if (controller.signal.aborted || requestGeneration !== generation) return
    if (backgroundRunId.value) {
      streamDisconnected.value = true
      return
    }
    error.value = message(err, 'admin.iqTests.runError')
  } finally {
    if (requestGeneration === generation && !backgroundBatchId.value) {
      if (result.value || !backgroundRunId.value) stopWatchingRun()
      else running.value = false
    }
  }
}
</script>
