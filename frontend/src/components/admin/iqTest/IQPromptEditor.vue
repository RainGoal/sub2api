<template>
  <BaseDialog :show="true" :title="t(id ? 'admin.iqTests.editPrompt' : 'admin.iqTests.newPrompt')" width="wide"
    :close-on-escape="!saving" :show-close-button="!saving" @close="emit('close')">
    <form id="iq-prompt-form" class="space-y-3" @submit.prevent="save">
      <div class="grid gap-3 sm:grid-cols-2">
        <label>
          <span class="input-label">{{ t('common.name') }}</span>
          <input v-model.trim="draft.name" class="input" required maxlength="200" />
        </label>
        <label>
          <span class="input-label">{{ t('admin.iqTests.slug') }}</span>
          <input v-model.trim="draft.slug" class="input" maxlength="100" pattern="[a-z0-9][a-z0-9_\-]*" />
        </label>
        <label>
          <span class="input-label">{{ t('admin.iqTests.category') }}</span>
          <select v-model="draft.category" class="input">
            <option v-for="value in categories" :key="value" :value="value">{{ t('admin.iqTests.categories.' + value) }}</option>
          </select>
        </label>
        <label>
          <span class="input-label">{{ t('admin.iqTests.renderMode') }}</span>
          <select v-model="draft.render_mode" class="input">
            <option v-for="value in renderModes" :key="value" :value="value">{{ t('admin.iqTests.modes.' + value) }}</option>
          </select>
        </label>
      </div>
      <label class="block">
        <span class="input-label">{{ t('admin.iqTests.description') }}</span>
        <textarea v-model="draft.description" rows="2" class="input"></textarea>
      </label>
      <label class="block">
        <span class="input-label">{{ t('admin.iqTests.systemPrompt') }}</span>
        <textarea v-model="draft.system_prompt" rows="3" class="input"></textarea>
      </label>
      <label class="block">
        <span class="input-label">{{ t('admin.iqTests.userPrompt') }}</span>
        <textarea v-model="draft.user_prompt" rows="5" class="input" required></textarea>
      </label>
      <div class="grid grid-cols-2 gap-3 sm:grid-cols-3">
        <label>
          <span class="input-label">{{ t('admin.iqTests.maxTokens') }}</span>
          <input v-model.number="draft.max_tokens" type="number" min="1" max="32768" class="input" required />
        </label>
        <label>
          <span class="input-label">{{ t('admin.iqTests.timeout') }}</span>
          <input v-model.number="draft.timeout_seconds" type="number" min="1" max="300" class="input" required />
        </label>
        <label>
          <span class="input-label">{{ t('admin.iqTests.temperature') }}</span>
          <input v-model.number="temperature" type="number" min="0" max="2" step="any" class="input" />
        </label>
        <label>
          <span class="input-label">{{ t('admin.iqTests.reasoningEffort') }}</span>
          <select v-model="draft.reasoning_effort" class="input">
            <option value="">{{ t('admin.iqTests.providerDefault') }}</option>
            <option v-for="effort in efforts" :key="effort" :value="effort">{{ t('admin.iqTests.efforts.' + effort) }}</option>
          </select>
        </label>
        <label>
          <span class="input-label">{{ t('admin.iqTests.sortOrder') }}</span>
          <input v-model.number="draft.sort_order" type="number" class="input" required />
        </label>
      </div>
      <label class="block">
        <span class="input-label">{{ t('admin.iqTests.validationRules') }}</span>
        <textarea v-model="validationRules" rows="3" class="input font-mono"></textarea>
      </label>
      <div class="flex flex-wrap gap-4 text-sm">
        <label class="flex items-center gap-2"><input v-model="draft.enabled" type="checkbox" />{{ t('admin.iqTests.enabled') }}</label>
        <label class="flex items-center gap-2"><input v-model="draft.allow_public" type="checkbox" />{{ t('admin.iqTests.allowPublic') }}</label>
      </div>
      <p v-if="error" class="text-sm text-red-700 dark:text-red-400" role="alert">{{ error }}</p>
    </form>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="saving" @click="emit('close')">{{ t('common.cancel') }}</button>
      <button form="iq-prompt-form" type="submit" class="btn btn-primary" :disabled="saving">{{ t('common.save') }}</button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { categories, iqTestsAPI, renderModes, type IQPrompt, type IQPromptInput } from '@/api/admin/iqTests'
import { extractApiErrorMessage } from '@/utils/apiError'

const props = defineProps<{ source?: IQPrompt; copy?: boolean }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const { t } = useI18n()
const source = props.source
const id = props.copy ? undefined : source?.id
const draft = reactive<IQPromptInput>({
  slug: props.copy ? '' : source?.slug,
  name: source ? (props.copy ? t('admin.iqTests.copyName', { name: source.name }) : source.name) : '',
  description: source?.description ?? '',
  category: source?.category ?? 'custom',
  render_mode: source?.render_mode ?? 'text',
  system_prompt: source?.system_prompt ?? '',
  user_prompt: source?.user_prompt ?? '',
  max_tokens: source?.max_tokens ?? 4096,
  temperature: source?.temperature,
  reasoning_effort: source?.reasoning_effort ?? '',
  timeout_seconds: source?.timeout_seconds ?? 120,
  validation_rules: source?.validation_rules ?? {},
  allow_public: source?.allow_public ?? false,
  enabled: source?.enabled ?? true,
  sort_order: source?.sort_order ?? 0
})
const temperature = ref<number | ''>(draft.temperature ?? '')
const validationRules = ref(JSON.stringify(draft.validation_rules, null, 2))
const efforts = ['minimal', 'low', 'medium', 'high', 'xhigh', 'max']
const saving = ref(false)
const error = ref('')

async function save() {
  if (saving.value) return
  error.value = ''
  try {
    const rules = JSON.parse(validationRules.value || '{}')
    if (!rules || typeof rules !== 'object' || Array.isArray(rules)) throw new Error()
    draft.validation_rules = rules
  } catch {
    error.value = t('admin.iqTests.invalidRules')
    return
  }
  saving.value = true
  try {
    await iqTestsAPI.savePrompt({
      ...draft,
      slug: draft.slug || null,
      reasoning_effort: draft.reasoning_effort || null,
      temperature: temperature.value === '' ? null : temperature.value
    }, id)
    emit('saved')
  } catch (err) {
    error.value = extractApiErrorMessage(err, t('admin.iqTests.saveError'))
  } finally {
    saving.value = false
  }
}
</script>
