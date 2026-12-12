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
          <input v-model.number="draft.timeout_seconds" type="number" min="1" max="600" class="input" required />
        </label>
        <label>
          <span class="input-label">{{ t('admin.iqTests.temperature') }}</span>
          <input v-model.number="temperature" type="number" min="0" max="2" step="any" class="input" />
        </label>
        <label>
          <span class="input-label">{{ t('admin.iqTests.reasoningEffort') }}</span>
          <select v-model="draft.reasoning_effort" class="input">
            <option value="">{{ t('admin.iqTests.providerDefault') }}</option>
            <option v-for="effort in reasoningEfforts" :key="effort" :value="effort">{{ t('admin.iqTests.efforts.' + effort) }}</option>
          </select>
        </label>
        <label>
          <span class="input-label">{{ t('admin.iqTests.sortOrder') }}</span>
          <input v-model.number="draft.sort_order" type="number" class="input" required />
        </label>
      </div>
      <fieldset class="space-y-3 rounded-lg border border-gray-200 p-3 dark:border-dark-600">
        <legend class="px-1 text-sm font-semibold">{{ t('admin.iqTests.ruleScoring') }}</legend>
        <label class="flex items-center gap-2 text-sm">
          <input v-model="usesExactText" type="checkbox" />
          {{ t('admin.iqTests.rules.exact_text') }}
        </label>
        <textarea v-if="usesExactText" v-model="exactText" :aria-label="t('admin.iqTests.rules.exact_text')" rows="2" class="input font-mono"></textarea>
        <p id="iq-rule-line-hint" class="text-xs text-gray-600 dark:text-gray-400">{{ t('admin.iqTests.ruleLineHint') }}</p>
        <div class="grid gap-3 sm:grid-cols-2">
          <label v-for="rule in lineRuleNames" :key="rule">
            <span class="input-label">{{ t('admin.iqTests.rules.' + rule) }}</span>
            <textarea v-model="lineRules[rule]" aria-describedby="iq-rule-line-hint" rows="2" class="input font-mono"></textarea>
          </label>
          <label>
            <span class="input-label">{{ t('admin.iqTests.rules.regex_match') }}</span>
            <input v-model="regex" class="input font-mono" maxlength="1024" aria-describedby="iq-regex-hint" />
            <span id="iq-regex-hint" class="mt-1 block text-xs text-gray-600 dark:text-gray-400">{{ t('admin.iqTests.regexHint') }}</span>
          </label>
          <label>
            <span class="input-label">{{ t('admin.iqTests.rules.min_output_chars') }}</span>
            <input v-model.number="minOutputChars" type="number" min="0" class="input" />
          </label>
        </div>
        <div class="space-y-2">
          <p class="text-sm font-medium">{{ t('admin.iqTests.rules.expected_json_fields') }}</p>
          <p class="text-xs text-gray-600 dark:text-gray-400">{{ t('admin.iqTests.jsonFieldHint') }}</p>
          <div v-for="(entry, index) in expectedFields" :key="entry.id" class="grid gap-2 sm:grid-cols-[1fr_1fr_auto]">
            <input v-model.trim="entry.path" class="input font-mono" :aria-label="t('admin.iqTests.jsonFieldPath')" placeholder="check.sum" />
            <input v-model="entry.value" class="input font-mono" :aria-label="t('admin.iqTests.jsonFieldValue')" placeholder="30" />
            <button type="button" class="btn btn-secondary btn-sm" @click="expectedFields.splice(index, 1)">{{ t('admin.iqTests.removeRuleField') }}</button>
          </div>
          <button type="button" class="btn btn-secondary btn-sm" @click="addExpectedField()">{{ t('admin.iqTests.addRuleField') }}</button>
        </div>
        <div v-if="draft.render_mode === 'svg' || draft.render_mode === 'html'" class="grid gap-3 sm:grid-cols-2">
          <label>
            <span class="input-label">{{ t('admin.iqTests.rules.min_svg_primitives') }}</span>
            <input v-model.number="minSVGPrimitives" type="number" min="0" class="input" />
          </label>
          <label>
            <span class="input-label">{{ t('admin.iqTests.rules.min_artifact_bytes') }}</span>
            <input v-model.number="minArtifactBytes" type="number" min="0" class="input" />
          </label>
          <label class="flex items-center gap-2 text-sm"><input v-model="requireViewBox" type="checkbox" />{{ t('admin.iqTests.rules.require_viewbox') }}</label>
          <label class="flex items-center gap-2 text-sm"><input v-model="requireAnimation" type="checkbox" />{{ t('admin.iqTests.rules.require_animation') }}</label>
        </div>
      </fieldset>
      <fieldset class="space-y-3 rounded-lg border border-gray-200 p-3 dark:border-dark-600">
        <legend class="px-1 text-sm font-semibold">{{ t('admin.iqTests.judgePromptSettings') }}</legend>
        <label class="flex items-center gap-2 text-sm"><input v-model="draft.judge_enabled" type="checkbox" />{{ t('admin.iqTests.judgePromptEnabled') }}</label>
        <label class="block">
          <span class="input-label">{{ t('admin.iqTests.rubric') }}</span>
          <textarea v-model="draft.judge_rubric" rows="3" class="input" :placeholder="t('admin.iqTests.rubricDefault')" />
        </label>
        <div class="grid gap-3 sm:grid-cols-2">
          <label><span class="input-label">{{ t('admin.iqTests.passScore') }}</span><input v-model.number="draft.pass_score" type="number" min="0" max="100" step="any" class="input" required /></label>
          <label><span class="input-label">{{ t('admin.iqTests.excellentScore') }}</span><input v-model.number="draft.excellent_score" type="number" min="0" max="100" step="any" class="input" required /></label>
        </div>
      </fieldset>
      <div class="flex flex-wrap gap-4 text-sm">
        <label class="flex items-center gap-2"><input v-model="draft.enabled" type="checkbox" />{{ t('admin.iqTests.enabled') }}</label>
        <label class="flex items-center gap-2"><input v-model="draft.allow_public" name="allow_public" type="checkbox" />{{ t('admin.iqTests.allowPublic') }}</label>
      </div>
      <fieldset v-if="draft.allow_public" :disabled="saving" class="space-y-3 rounded-lg border border-gray-200 p-3 dark:border-dark-600">
        <legend class="px-1 text-sm font-semibold">{{ t('admin.iqTests.publicDetails') }}</legend>
        <p class="text-xs text-gray-600 dark:text-gray-400">{{ t('admin.iqTests.publicDetailsHint') }}</p>
        <div class="grid gap-3 text-sm sm:grid-cols-2">
          <label class="flex items-center gap-2">
            <input v-model="draft.public_show_prompt" name="public_show_prompt" type="checkbox" />
            {{ t('admin.iqTests.publicShowPrompt') }}
          </label>
          <label class="flex items-center gap-2">
            <input v-model="draft.public_show_response" name="public_show_response" type="checkbox" />
            {{ t('admin.iqTests.publicShowResponse') }}
          </label>
          <label v-if="draft.render_mode === 'svg' || draft.render_mode === 'html'" class="flex items-center gap-2">
            <input v-model="draft.public_show_artifact" name="public_show_artifact" type="checkbox" />
            {{ t('admin.iqTests.publicShowArtifact') }}
          </label>
          <label class="flex items-center gap-2">
            <input v-model="draft.public_show_explanation" name="public_show_explanation" type="checkbox" />
            {{ t('admin.iqTests.publicShowExplanation') }}
          </label>
        </div>
        <p class="text-xs text-gray-600 dark:text-gray-400">{{ t('admin.iqTests.publicDetailConsentHint') }}</p>
        <p v-if="draft.public_show_response || draft.public_show_artifact" class="text-xs text-amber-800 dark:text-amber-300">
          {{ t('admin.iqTests.publicContentWarning') }}
        </p>
      </fieldset>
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
import { categories, iqTestsAPI, reasoningEfforts, renderModes, type IQPrompt, type IQPromptInput, type IQValidationRules } from '@/api/admin/iqTests'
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
  max_tokens: source?.max_tokens ?? 16384,
  temperature: source?.temperature,
  reasoning_effort: source?.reasoning_effort ?? '',
  timeout_seconds: source?.timeout_seconds ?? 120,
  validation_rules: source?.validation_rules ?? {},
  judge_enabled: source?.judge_enabled ?? false,
  judge_rubric: source?.judge_rubric ?? '',
  pass_score: source?.pass_score ?? 60,
  excellent_score: source?.excellent_score ?? 85,
  allow_public: !props.copy && source?.allow_public === true,
  public_show_prompt: !props.copy && source?.public_show_prompt === true,
  public_show_response: !props.copy && source?.public_show_response === true,
  public_show_artifact: !props.copy && source?.public_show_artifact === true,
  public_show_explanation: !props.copy && source?.public_show_explanation === true,
  enabled: source?.enabled ?? true,
  sort_order: source?.sort_order ?? 0
})
const temperature = ref<number | ''>(draft.temperature ?? '')
const initialRules = draft.validation_rules
const lineRuleNames = ['must_contain_all', 'must_contain_any', 'must_not_contain', 'required_keys'] as const
const lineRules = reactive({
  must_contain_all: initialRules.must_contain_all?.join('\n') ?? '',
  must_contain_any: initialRules.must_contain_any?.join('\n') ?? '',
  must_not_contain: initialRules.must_not_contain?.join('\n') ?? '',
  required_keys: initialRules.required_keys?.join('\n') ?? ''
})
const usesExactText = ref(initialRules.exact_text != null)
const exactText = ref(initialRules.exact_text ?? '')
const regex = ref(initialRules.regex_match ?? '')
const minOutputChars = ref<number | ''>(initialRules.min_output_chars ?? '')
const minSVGPrimitives = ref<number | ''>(initialRules.min_svg_primitives ?? '')
const minArtifactBytes = ref<number | ''>(initialRules.min_artifact_bytes ?? '')
const requireViewBox = ref(initialRules.require_viewbox ?? false)
const requireAnimation = ref(initialRules.require_animation ?? false)
const expectedFields = ref<{ id: number; path: string; value: string }[]>([])
let fieldID = 0
function addExpectedField(path = '', value = '') {
  expectedFields.value.push({ id: fieldID++, path, value })
}
for (const [path, value] of Object.entries(initialRules.expected_json_fields ?? {})) {
  addExpectedField(path, JSON.stringify(value))
}
const saving = ref(false)
const error = ref('')

function collectRules(): IQValidationRules {
  const fields = new Map<string, unknown>()
  for (const { path, value } of expectedFields.value) {
    if (!path && !value.trim()) continue
    if (!path || path.split('.').some(part => !part.trim()) || fields.has(path)) throw new Error()
    fields.set(path, JSON.parse(value))
  }
  const rules: IQValidationRules = {
    ...initialRules,
    exact_text: usesExactText.value ? exactText.value : undefined,
    regex_match: regex.value || undefined,
    min_output_chars: minOutputChars.value || undefined,
    expected_json_fields: fields.size ? Object.fromEntries(fields) : undefined,
    min_svg_primitives: minSVGPrimitives.value || undefined,
    min_artifact_bytes: minArtifactBytes.value || undefined,
    require_viewbox: requireViewBox.value || undefined,
    require_animation: requireAnimation.value || undefined
  }
  for (const rule of lineRuleNames) {
    const values = lineRules[rule].split(/\r?\n/).filter(value => value.trim())
    rules[rule] = values.length ? values : undefined
  }
  return Object.fromEntries(Object.entries(rules).filter(([, value]) => value !== undefined))
}

async function save() {
  if (saving.value) return
  error.value = ''
  try {
    draft.validation_rules = collectRules()
  } catch {
    error.value = t('admin.iqTests.invalidJSONFields')
    return
  }
  if (new TextEncoder().encode(regex.value).length > 1024) {
    error.value = t('admin.iqTests.regexHint')
    return
  }
  saving.value = true
  try {
    await iqTestsAPI.savePrompt({
      ...draft,
      public_show_prompt: draft.allow_public && draft.public_show_prompt,
      public_show_response: draft.allow_public && draft.public_show_response,
      public_show_artifact: draft.allow_public && ['svg', 'html'].includes(draft.render_mode) && draft.public_show_artifact,
      public_show_explanation: draft.allow_public && draft.public_show_explanation,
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
