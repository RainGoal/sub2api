<template>
  <BaseDialog :show="true" :title="t(source ? 'common.edit' : 'admin.iqTests.newSchedule')" width="wide"
    :close-on-escape="!saving" :show-close-button="!saving" @close="close">
    <form id="iq-schedule-form" class="space-y-4" @submit.prevent="save">
      <p v-if="error" class="break-words text-sm text-red-700 dark:text-red-400" role="alert">{{ error }}</p>
      <label class="block">
        <span class="input-label">{{ t('admin.iqTests.scheduleName') }}</span>
        <input v-model.trim="draft.name" class="input" maxlength="200" required :disabled="saving" />
      </label>
      <div class="grid gap-3 sm:grid-cols-2">
        <label>
          <span class="input-label">{{ t('admin.iqTests.groupId') }}</span>
          <select v-model="draft.group_id" class="input" required :disabled="saving">
            <option disabled :value="0">–</option>
            <option v-for="group in groups" :key="group.id" :value="group.id">{{ group.name }}</option>
          </select>
        </label>
        <label>
          <span class="input-label">{{ t('admin.iqTests.model') }}</span>
          <input v-model.trim="draft.model_id" class="input" list="iq-schedule-models" maxlength="240" required :disabled="saving" />
          <datalist id="iq-schedule-models">
            <option v-for="model in models" :key="model" :value="model" />
          </datalist>
          <span v-if="loadingModels" role="status" class="text-xs text-gray-500 dark:text-gray-400">{{ t('common.loading') }}</span>
        </label>
        <label>
          <span class="input-label">{{ t('admin.iqTests.prompt') }}</span>
          <select v-model="draft.prompt_id" class="input" required :disabled="saving || !enabledPrompts.length">
            <option disabled :value="0">–</option>
            <option v-for="prompt in enabledPrompts" :key="prompt.id" :value="prompt.id">{{ prompt.name }}</option>
          </select>
          <span v-if="!enabledPrompts.length" class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.iqTests.noPrompts') }}</span>
        </label>
        <label>
          <span class="input-label">{{ t('admin.iqTests.maxResults') }}</span>
          <input v-model.number="draft.max_results" class="input" type="number" min="1" max="200" required :disabled="saving" />
        </label>
      </div>
      <label class="block">
        <span class="input-label">{{ t('admin.iqTests.cronExpression') }}</span>
        <input v-model.trim="draft.cron_expression" class="input font-mono" maxlength="128" required
          aria-describedby="iq-cron-hint" :disabled="saving" />
      </label>
      <p id="iq-cron-hint" class="text-sm text-gray-600 dark:text-gray-400">{{ t('admin.iqTests.cronHint') }}</p>
      <div class="flex flex-wrap gap-2">
        <button v-for="preset in presets" :key="preset.key" type="button" class="btn btn-secondary btn-sm"
          :disabled="saving" @click="draft.cron_expression = preset.value">{{ t('admin.iqTests.' + preset.key) }}</button>
      </div>
      <label class="flex items-center gap-2">
        <input v-model="draft.enabled" type="checkbox" :disabled="saving" />
        {{ t('admin.iqTests.enabled') }}
      </label>
      <label class="flex items-center gap-2">
        <input v-model="draft.publish_to_public" type="checkbox" :disabled="saving || !canPublish" />
        {{ t('admin.iqTests.autoPublish') }}
      </label>
      <p v-if="!canPublish" class="text-sm text-gray-600 dark:text-gray-400">{{ t('admin.iqTests.schedulePublicHint') }}</p>
    </form>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="saving" @click="close">{{ t('common.cancel') }}</button>
      <button type="submit" class="btn btn-primary" form="iq-schedule-form" :disabled="saving || !valid">
        {{ t(saving ? 'common.loading' : 'common.save') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { iqTestsAPI, type IQPrompt, type IQSchedule, type IQScheduleInput } from '@/api/admin/iqTests'
import BaseDialog from '@/components/common/BaseDialog.vue'
import type { AdminGroup } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'

const props = defineProps<{ groups: AdminGroup[]; prompts: IQPrompt[]; groupId?: number; source?: IQSchedule }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const { t } = useI18n()
const { source } = props
const draft = reactive<IQScheduleInput>({
  name: source?.name ?? '',
  group_id: source?.group_id ?? props.groupId ?? 0,
  prompt_id: source?.prompt_id ?? 0,
  model_id: source?.model_id ?? '',
  cron_expression: source?.cron_expression ?? '0 */6 * * *',
  enabled: source?.enabled ?? true,
  publish_to_public: source?.publish_to_public ?? false,
  max_results: source?.max_results ?? 30
})

const presets = [
  { key: 'cronEverySixHours', value: '0 */6 * * *' },
  { key: 'cronEveryMorning', value: '0 9 * * *' },
  { key: 'cronMorningAndEvening', value: '0 9,21 * * *' }
]
const saving = ref(false)
const error = ref('')
const models = ref<string[]>([])
const loadingModels = ref(false)
const enabledPrompts = computed(() => props.prompts.filter(prompt => prompt.enabled))
const canPublish = computed(() => enabledPrompts.value.some(prompt => prompt.id === draft.prompt_id && prompt.allow_public))
const group = computed(() => props.groups.find(item => item.id === draft.group_id))
const valid = computed(() => Boolean(group.value && draft.name && draft.model_id && draft.cron_expression &&
  enabledPrompts.value.some(prompt => prompt.id === draft.prompt_id) &&
  Number.isInteger(draft.max_results) && draft.max_results >= 1 && draft.max_results <= 200))

watch(canPublish, allowed => {
  if (!allowed) draft.publish_to_public = false
}, { immediate: true })

watch(group, async (selected, _previous, onCleanup) => {
  models.value = []
  loadingModels.value = Boolean(selected)
  if (!selected) return
  let current = true
  onCleanup(() => { current = false })
  try {
    const candidates = await adminAPI.groups.getModelAllowlistCandidates(selected.id, selected.platform)
    if (current) models.value = Array.from(new Set(candidates))
  } catch (err) {
    if (current && !(err && typeof err === 'object' && 'reason' in err && err.reason === 'SIMPLE_MODE_OPERATION_UNSUPPORTED')) {
      error.value = extractApiErrorMessage(err, t('admin.iqTests.loadError'))
    }
  } finally {
    if (current) loadingModels.value = false
  }
}, { immediate: true })

function close() {
  if (!saving.value) emit('close')
}

async function save() {
  if (saving.value || !valid.value) return
  saving.value = true
  error.value = ''
  try {
    await iqTestsAPI.saveSchedule({ ...draft, publish_to_public: canPublish.value && draft.publish_to_public }, source?.id)
    emit('saved')
  } catch (err) {
    error.value = err && typeof err === 'object' && 'status' in err && err.status === 403
      ? t('admin.iqTests.forbidden')
      : extractApiErrorMessage(err, t('admin.iqTests.saveError'))
  } finally {
    saving.value = false
  }
}
</script>
