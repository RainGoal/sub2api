<template>
  <section class="card min-w-0 [overflow-wrap:anywhere]" aria-labelledby="claude-pool-settings-title">
    <div class="border-b border-gray-100 px-4 py-4 dark:border-dark-700 sm:px-6">
      <h2 id="claude-pool-settings-title" class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t(prefix + 'title') }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t(prefix + 'description') }}</p>
    </div>

    <div v-if="loading" role="status" class="p-4 text-sm text-gray-500 dark:text-gray-400 sm:p-6">
      {{ t('common.loading') }}
    </div>
    <div v-else-if="!settings" class="flex flex-wrap items-center justify-between gap-3 p-4 sm:p-6">
      <p v-if="error" role="alert" class="text-sm text-red-700 dark:text-red-300">{{ error }}</p>
      <button type="button" class="btn btn-secondary btn-sm" @click="load">
        {{ t('common.tryAgain') }}
      </button>
    </div>
    <template v-else>
      <fieldset :disabled="busy" class="min-w-0 space-y-5 p-4 sm:p-6">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <label for="claude-pool-enabled" class="input-label mb-0">{{ t(prefix + 'enabled') }}</label>
          <Toggle id="claude-pool-enabled" v-model="form.enabled" />
        </div>
        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div>
            <label for="claude-pool-api-url" class="input-label">{{ t(prefix + 'apiUrl') }}</label>
            <input id="claude-pool-api-url" v-model.trim="form.api_url" type="url" class="input" @keydown.enter.prevent />
            <p class="input-hint">{{ t(prefix + 'apiUrlHint') }}</p>
          </div>
          <div>
            <label for="claude-pool-ttl" class="input-label">{{ t(prefix + 'cacheTtl') }}</label>
            <input id="claude-pool-ttl" v-model.number="form.cache_ttl_seconds" type="number" min="30" max="300" step="1" class="input" @keydown.enter.prevent />
            <p class="input-hint">{{ t(prefix + 'cacheTtlHint') }}</p>
          </div>
          <div>
            <label for="claude-pool-access-key" class="input-label">{{ t(prefix + 'accessKey') }}</label>
            <input id="claude-pool-access-key" v-model.trim="form.access_key" type="text" autocomplete="off" spellcheck="false" class="input font-mono" @keydown.enter.prevent />
          </div>
          <div>
            <label for="claude-pool-secret-key" class="input-label">{{ t(prefix + 'secretKey') }}</label>
            <input
              id="claude-pool-secret-key"
              v-model="secretKey"
              type="password"
              autocomplete="new-password"
              class="input font-mono"
              :disabled="clearSecretKey"
              :placeholder="settings.secret_key_configured ? settings.secret_key_masked || t(prefix + 'secretConfigured') : undefined"
              @keydown.enter.prevent
            />
            <div v-if="settings.secret_key_configured" class="mt-2 flex flex-wrap items-center justify-between gap-2">
              <p class="text-xs text-gray-500 dark:text-gray-400">{{ t(prefix + 'secretHint') }}</p>
              <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
                <input v-model="clearSecretKey" type="checkbox" class="rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-500 dark:bg-dark-800" />
                {{ t(prefix + 'clearSecret') }}
              </label>
            </div>
          </div>
        </div>
      </fieldset>

      <div class="space-y-3 border-t border-gray-100 px-4 py-4 dark:border-dark-700 sm:px-6">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="flex min-w-0 flex-wrap gap-2">
            <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || dirty" @click="check('balance')">
              {{ t(prefix + (checking === 'balance' ? 'checking' : 'checkBalance')) }}
            </button>
            <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || dirty" @click="check('nodes')">
              {{ t(prefix + (checking === 'nodes' ? 'checking' : 'checkNodes')) }}
            </button>
          </div>
          <button type="button" class="btn btn-primary btn-sm" :disabled="busy || !dirty" @click="save">
            {{ t(saving ? 'common.saving' : prefix + 'save') }}
          </button>
        </div>

        <p v-if="dirty" class="text-xs text-gray-500 dark:text-gray-400">{{ t(prefix + 'saveBeforeCheck') }}</p>
        <p v-if="error" role="alert" class="text-sm text-red-700 dark:text-red-300">{{ error }}</p>
        <p v-if="saved" role="status" class="text-sm text-green-700 dark:text-green-300">{{ t(prefix + 'saved') }}</p>
        <div
          v-if="result && !dirty"
          class="rounded-lg border p-3 text-sm"
          :class="result.ok ? 'border-green-200 bg-green-50 text-green-800 dark:border-green-900 dark:bg-green-900/20 dark:text-green-200' : 'border-red-200 bg-red-50 text-red-800 dark:border-red-900 dark:bg-red-900/20 dark:text-red-200'"
          role="status"
        >
          <template v-if="result.ok">
            {{ result.scope === 'nodes' ? t(prefix + 'nodesOk', { count: result.node_count ?? 0, duration: result.duration_ms }) : t(prefix + 'balanceOk', { duration: result.duration_ms }) }}
          </template>
          <template v-else>
            <p class="font-medium">{{ t(prefix + 'checkFailed') }}</p>
            <p v-if="result.message" class="mt-1">{{ result.message }}</p>
            <dl class="mt-1 flex flex-wrap gap-x-4 gap-y-1">
              <div v-if="result.code" class="flex flex-wrap items-baseline gap-1">
                <dt>{{ t(prefix + 'errorCode') }}</dt>
                <dd class="break-all font-mono">{{ result.code }}</dd>
              </div>
              <div v-if="result.request_id" class="flex flex-wrap items-baseline gap-1">
                <dt>{{ t(prefix + 'requestId') }}</dt>
                <dd class="break-all font-mono">{{ result.request_id }}</dd>
              </div>
              <div v-if="result.retry_after" class="flex flex-wrap items-baseline gap-1">
                <dt>{{ t(prefix + 'retryAfter') }}</dt>
                <dd>{{ result.retry_after }}</dd>
              </div>
            </dl>
          </template>
        </div>
      </div>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
import { extractApiErrorMessage } from '@/utils/apiError'
import {
  claudePoolAPI,
  type ClaudePoolCheckResult,
  type ClaudePoolCheckScope,
  type ClaudePoolSettings,
  type UpdateClaudePoolSettings
} from '@/api/admin/claudePool'

const props = defineProps<{ active: boolean }>()
const { t } = useI18n()
const prefix = 'admin.claudePoolSettings.'

const settings = ref<ClaudePoolSettings | null>(null)
const form = reactive<UpdateClaudePoolSettings>({ enabled: false, api_url: '', access_key: '', cache_ttl_seconds: 30 })
const secretKey = ref('')
const clearSecretKey = ref(false)
const loading = ref(false)
const saving = ref(false)
const saved = ref(false)
const checking = ref<ClaudePoolCheckScope | null>(null)
const result = ref<ClaudePoolCheckResult | null>(null)
const error = ref('')
const busy = computed(() => loading.value || saving.value || checking.value !== null)
const trimmedSecretKey = computed(() => secretKey.value.trim())
const dirty = computed(() => settings.value !== null && (
  form.enabled !== settings.value.enabled || form.api_url !== settings.value.api_url ||
  form.access_key !== settings.value.access_key || form.cache_ttl_seconds !== settings.value.cache_ttl_seconds ||
  trimmedSecretKey.value !== '' || clearSecretKey.value
))

function useSettings(next: ClaudePoolSettings) {
  settings.value = next
  form.enabled = next.enabled
  form.api_url = next.api_url
  form.access_key = next.access_key
  form.cache_ttl_seconds = next.cache_ttl_seconds
  secretKey.value = ''
  clearSecretKey.value = false
}

async function load() {
  if (busy.value) return
  loading.value = true
  error.value = ''
  try {
    useSettings(await claudePoolAPI.getSettings())
  } catch (cause) {
    error.value = extractApiErrorMessage(cause, t(prefix + 'loadFailed'))
  } finally {
    loading.value = false
  }
}

async function save() {
  if (busy.value || !dirty.value) return
  const ttl = form.cache_ttl_seconds
  if (!Number.isInteger(ttl) || ttl < 30 || ttl > 300) {
    error.value = t(prefix + 'cacheTtlHint')
    return
  }
  const payload: UpdateClaudePoolSettings = { ...form }
  if (clearSecretKey.value) payload.clear_secret_key = true
  else if (trimmedSecretKey.value) payload.secret_key = trimmedSecretKey.value

  saving.value = true
  saved.value = false
  error.value = ''
  result.value = null
  try {
    useSettings(await claudePoolAPI.updateSettings(payload))
    saved.value = true
  } catch (cause) {
    error.value = extractApiErrorMessage(cause, t(prefix + 'saveFailed'))
  } finally {
    saving.value = false
  }
}

async function check(scope: ClaudePoolCheckScope) {
  if (busy.value || dirty.value || !settings.value) return
  checking.value = scope
  saved.value = false
  result.value = null
  error.value = ''
  try {
    result.value = await claudePoolAPI.check(scope)
  } catch (cause) {
    error.value = extractApiErrorMessage(cause, t(prefix + 'checkFailed'))
  } finally {
    checking.value = null
  }
}

watch(() => props.active, active => {
  if (active && !settings.value) void load()
}, { immediate: true })

watch(dirty, changed => {
  if (changed) {
    saved.value = false
    result.value = null
    error.value = ''
  }
})
</script>

<style scoped>
.btn {
  max-width: 100%;
  min-width: 0;
  white-space: normal;
  text-align: center;
}
</style>
