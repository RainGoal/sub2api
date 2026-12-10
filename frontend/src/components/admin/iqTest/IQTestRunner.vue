<template>
  <BaseDialog :show="show" :title="t('admin.iqTests.title') + ' · ' + target.name" width="wide" @close="emit('close')">
    <div class="space-y-4">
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
        <button class="btn btn-primary" type="submit" :disabled="running || !modelId || (promptId === '' && !customPrompt.trim())">
          {{ t(running ? 'admin.iqTests.statuses.running' : 'admin.iqTests.run') }}
        </button>
      </form>
      <section v-if="running" class="space-y-2" aria-live="polite">
        <h4 class="text-sm font-semibold">{{ t('admin.iqTests.liveOutput') }}</h4>
        <pre v-if="streamedText" class="max-h-64 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-800">{{ streamedText }}</pre>
        <details v-if="thinkingText" class="text-sm">
          <summary>{{ t('admin.iqTests.thinking') }}</summary>
          <pre class="max-h-52 overflow-auto whitespace-pre-wrap break-words text-xs">{{ thinkingText }}</pre>
        </details>
      </section>
      <template v-if="result">
        <IQRunResult :run="result" />
        <IQRunReview :run="result" :prompt-allows-public="prompts.find(item => item.id === result?.prompt_id)?.allow_public" @saved="result = $event" />
      </template>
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
import { onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { iqTestsAPI, renderModes, type IQPrompt, type IQRenderMode, type IQRun, type IQRunRequest, type IQTargetType } from '@/api/admin/iqTests'
import type { GroupPlatform } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'
import BaseDialog from '@/components/common/BaseDialog.vue'
import IQRunResult from './IQRunResult.vue'
import IQRunReview from './IQRunReview.vue'

const props = defineProps<{
  show: boolean
  target: { id: number; name: string; type: IQTargetType; platform?: GroupPlatform }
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
const streamedText = ref('')
const thinkingText = ref('')
let generation = 0
let runController: AbortController | undefined

function message(err: unknown, key: string) {
  if (err && typeof err === 'object' && 'status' in err && err.status === 403) {
    return t('admin.iqTests.forbidden')
  }
  return extractApiErrorMessage(err, t(key))
}

watch(() => [props.show, props.target.id, props.target.type] as const, async ([show, id, type]) => {
  const requestGeneration = ++generation
  runController?.abort()
  running.value = false
  openingRun.value = false
  if (!show) return
  loaded.value = false
  loading.value = true
  enabled.value = false
  error.value = ''
  recentError.value = ''
  recent.value = []
  result.value = undefined
  prompts.value = []
  models.value = []
  manualGroupModel.value = false
  modelId.value = ''
  promptId.value = ''
  customPrompt.value = ''
  renderMode.value = 'text'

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
  runController?.abort()
})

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
  if (!enabled.value || running.value || openingRun.value || !modelId.value) return
  const request: IQRunRequest = { model_id: modelId.value }
  if (promptId.value !== '') request.prompt_id = promptId.value
  else {
    request.custom_prompt = customPrompt.value.trim()
    request.render_mode = renderMode.value
    if (!request.custom_prompt) return
  }

  const requestGeneration = generation
  const { id, type } = props.target
  const controller = new AbortController()
  runController = controller
  running.value = true
  result.value = undefined
  error.value = ''
  streamedText.value = ''
  thinkingText.value = ''
  try {
    const completed = type === 'account'
      ? await iqTestsAPI.runAccount(id, request, (event) => {
        if (requestGeneration !== generation) return
        if (event.type === 'content') streamedText.value = (streamedText.value + (event.text ?? '')).slice(0, 256 * 1024)
        if (event.type === 'thinking') thinkingText.value = (thinkingText.value + (event.text ?? '')).slice(0, 256 * 1024)
      }, controller.signal)
      : await iqTestsAPI.runGroup(id, request, controller.signal)
    if (requestGeneration !== generation) return
    result.value = completed
    if (type === 'account') await loadRecent(requestGeneration, id)
  } catch (err) {
    if (!controller.signal.aborted && requestGeneration === generation) error.value = message(err, 'admin.iqTests.runError')
  } finally {
    if (requestGeneration === generation) running.value = false
  }
}
</script>
