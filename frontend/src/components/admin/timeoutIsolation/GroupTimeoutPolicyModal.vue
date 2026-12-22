<template>
  <BaseDialog show width="wide" :title="label('settings') + ' · ' + group.name + ' #' + group.id"
    :close-on-escape="!saving" :show-close-button="!saving" @close="emit('close')">
    <p v-if="loading" role="status">{{ t('common.loading') }}</p>
    <fieldset v-else-if="policy" :disabled="saving || conflict" class="min-w-0 space-y-5 text-sm">
      <form id="timeout-policy" class="space-y-5" @submit.prevent="save">
        <section class="space-y-3">
          <label class="flex items-center gap-2 font-semibold">
            <input v-model="policy.enabled" name="enabled" type="checkbox" class="h-4 w-4" />
            {{ label('enable') }}
            <span class="ml-auto text-xs font-normal text-gray-600 dark:text-gray-400">{{ label('fullAdmin') }}</span>
          </label>
          <p v-if="!policy.enabled" class="rounded-lg bg-amber-50 p-3 text-amber-900 dark:bg-amber-900/30 dark:text-amber-200">
            {{ label('legacy') }}
          </p>
          <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <label v-for="field in limits" :key="field.key">
              <span class="input-label">{{ label(field.key) }}</span>
              <input v-model.number="policy[field.key]" class="input" :name="field.key" type="number"
                required :min="field.min" :max="field.max" />
            </label>
          </div>
          <p class="text-xs text-gray-600 dark:text-gray-400">{{ label('switchHint') }}</p>
          <div v-if="policy.large_request_replay_mode !== undefined"
            class="grid gap-2 rounded-lg bg-gray-50 p-3 sm:grid-cols-3 sm:items-center sm:gap-4 dark:bg-dark-800">
            <label>
              <span class="input-label">{{ label('largeReplay') }}</span>
              <select v-model="policy.large_request_replay_mode" class="input" name="large_request_replay_mode"
                aria-describedby="timeout-replay-hint">
                <option value="legacy">{{ label('replayLegacy') }}</option>
                <option value="observe">{{ label('replayObserve') }}</option>
                <option value="enabled">{{ label('replayEnabled') }}</option>
              </select>
            </label>
            <div id="timeout-replay-hint" class="space-y-1 text-xs leading-5 text-gray-600 sm:col-span-2 dark:text-gray-400">
              <p>{{ label('replayHint') }}</p>
              <p v-if="!policy.enabled || !policy.max_switches" role="status" class="text-amber-800 dark:text-amber-300">
                {{ label('replayInactive') }}
              </p>
            </div>
          </div>
        </section>

        <section class="space-y-3 border-t border-gray-200 pt-4 dark:border-dark-700">
          <label class="flex items-center gap-2 font-semibold">
            <input v-model="policy.isolate" name="isolate" type="checkbox" class="h-4 w-4" />
            {{ label('isolate') }}
          </label>
          <p class="text-xs text-gray-600 dark:text-gray-400">{{ label('thresholdHint') }}</p>
          <div class="grid gap-3 sm:grid-cols-3">
            <label v-for="field in isolation" :key="field.key">
              <span class="input-label">{{ label(field.key) }}</span>
              <input v-model.number="policy[field.key]" class="input" :name="field.key" type="number"
                required :min="field.min" :max="field.max" />
            </label>
          </div>
          <div v-if="policy.min_available !== undefined" class="rounded-lg bg-gray-50 p-3 dark:bg-dark-800">
            <label class="flex flex-wrap items-center gap-2 font-medium">
              {{ label('minAvailable') }}
              <input v-model.number="policy.min_available" name="min_available" type="number" class="input w-24"
                min="0" max="100000" step="1" required aria-describedby="timeout-floor-hint" />
            </label>
            <p id="timeout-floor-hint" class="mt-2 text-xs leading-5 text-gray-600 dark:text-gray-400">{{ label('floorHint') }}</p>
            <p v-if="baseAvailable != null && policy.min_available > baseAvailable"
              class="mt-2 text-xs text-amber-800 dark:text-amber-300" role="status">
              {{ label('floorWarning', { count: baseAvailable }) }}
            </p>
          </div>
        </section>

        <section class="space-y-3 border-t border-gray-200 pt-4 dark:border-dark-700">
          <div class="grid gap-3 sm:grid-cols-3">
            <label>
              <span class="input-label">{{ label('recovery') }}</span>
              <select v-model="policy.recovery_mode" class="input" name="recovery_mode">
                <option value="auto">{{ label('auto') }}</option>
                <option value="manual">{{ label('manual') }}</option>
              </select>
            </label>
            <label v-if="policy.recovery_mode === 'auto'" class="sm:col-span-2">
              <span class="input-label">{{ label('cron') }}</span>
              <input v-model.trim="policy.recovery_cron" class="input font-mono" name="recovery_cron"
                required placeholder="*/5 * * * *" />
            </label>
          </div>
          <div v-if="policy.recovery_mode === 'auto'" class="grid gap-3 sm:grid-cols-3">
            <label v-for="field in recovery" :key="field.key">
              <span class="input-label">{{ label(field.key) }}</span>
              <input v-model.number="policy[field.key]" class="input" :name="field.key" type="number"
                required min="1" :max="field.max" />
            </label>
          </div>
          <p class="text-xs text-gray-600 dark:text-gray-400">{{ label(policy.recovery_mode === 'auto' ? 'autoHint' : 'manualHint') }}</p>
          <label class="flex items-start gap-2">
            <input v-model="policy.notify" name="notify" type="checkbox" class="mt-0.5 h-4 w-4 shrink-0" />
            <span>{{ label('notify') }} <span class="text-xs text-gray-600 dark:text-gray-400">{{ label('notifyHint') }}</span></span>
          </label>
        </section>
      </form>
      <TimeoutAccountOverrides v-model="policy.overrides" :group-id="group.id" :isolate="policy.isolate"
        class="border-t border-gray-200 pt-4 dark:border-dark-700" />
    </fieldset>

    <template #footer>
      <div class="flex w-full flex-wrap items-center justify-between gap-3">
        <p v-if="error || invalid" role="alert" class="min-w-0 flex-1 break-words text-sm text-red-700 dark:text-red-400">{{ error || invalid }}</p>
        <RouterLink v-else-if="!saving" :to="{ name: 'AdminTimeoutIsolation', query: { group_id: group.id } }"
          class="text-sm font-medium text-primary-700 dark:text-primary-300">{{ label('monitor') }}</RouterLink>
        <div class="ml-auto flex gap-2">
          <button type="button" class="btn btn-secondary" :disabled="saving" @click="emit('close')">{{ t('common.cancel') }}</button>
          <button v-if="conflict || (!policy && error)" type="button" class="btn btn-primary" @click="load">{{ t('common.refresh') }}</button>
          <button v-else type="submit" form="timeout-policy" class="btn btn-primary" :disabled="!policy || saving || !!invalid">
            {{ t(saving ? 'common.saving' : 'common.save') }}
          </button>
        </div>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { timeoutIsolationAPI, type TimeoutPolicy } from '@/api/admin/timeoutIsolation'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { useAppStore } from '@/stores/app'
import type { AdminGroup } from '@/types'
import TimeoutAccountOverrides from './TimeoutAccountOverrides.vue'
import { useTimeoutLabels } from './useTimeoutLabels'

const props = defineProps<{ group: Pick<AdminGroup, 'id' | 'name'> }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const { label, message } = useTimeoutLabels()
const app = useAppStore()
const limits = [
  { key: 'timeout_seconds', min: 1, max: 3600 },
  { key: 'high_timeout_seconds', min: 1, max: 3600 },
  { key: 'max_switches', min: 0, max: 100 },
  { key: 'total_seconds', min: 1, max: 86400 }
] as const
const isolation = [
  { key: 'window_minutes', min: 1, max: 525600 },
  { key: 'threshold', min: 1, max: 100000 },
  { key: 'cooldown_minutes', min: 0, max: 525600 }
] as const
const recovery = [
  { key: 'passes', max: 100000 },
  { key: 'max_probes', max: 100000 },
  { key: 'max_minutes', max: 525600 }
] as const
const policy = ref<TimeoutPolicy>()
const baseAvailable = ref<number | null>()
let original: TimeoutPolicy
const error = ref('')
const conflict = ref(false)
const saving = ref(false)
const loading = ref(false)
const invalid = computed(() => {
  const p = policy.value
  if (p?.min_available !== undefined && (!Number.isInteger(p.min_available) || p.min_available < 0 || p.min_available > 100000)) {
    return label('invalidFloor')
  }
  if (!p || p.recovery_mode !== 'auto') return ''
  if (p.recovery_cron.trim().split(/\s+/).length !== 5) return label('invalidCron')
  if (p.max_probes < p.passes) return label('invalidProbes')
  if (p.max_minutes <= p.cooldown_minutes) return label('invalidDuration')
  return ''
})

async function load() {
  if (loading.value) return
  loading.value = true
  policy.value = undefined
  error.value = ''
  conflict.value = false
  try {
    const { base_available, ...data } = await timeoutIsolationAPI.policy(props.group.id)
    baseAvailable.value = base_available
    original = data
    policy.value = { ...data, overrides: { ...data.overrides } }
  } catch (err) {
    error.value = message(err)
  } finally {
    loading.value = false
  }
}

async function save() {
  const draft = policy.value
  if (!draft || saving.value || conflict.value || invalid.value) return
  saving.value = true
  error.value = ''
  try {
    const payload = { ...draft, group_id: props.group.id }
    // Hidden automatic settings may have been partially edited before switching modes.
    if (payload.recovery_mode === 'manual') {
      for (const { key, max } of recovery) {
        if (!Number.isInteger(payload[key]) || payload[key] < 1 || payload[key] > max) payload[key] = original[key]
      }
    }
    await timeoutIsolationAPI.save(payload)
    app.showSuccess(t('common.saved'))
    emit('close')
  } catch (err) {
    conflict.value = (err as { status?: number })?.status === 409
    error.value = message(err, 'saveError')
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>
