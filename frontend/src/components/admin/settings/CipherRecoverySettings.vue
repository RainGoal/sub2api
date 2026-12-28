<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { CipherRecoverySettings, CipherRecoveryStats, CipherRecoveryMode } from '@/api/admin/settings'
import Toggle from '@/components/common/Toggle.vue'
import { downgrades, modes } from './cipherRecovery'

const draft = defineModel<CipherRecoverySettings>({ required: true })
const keys = defineModel<string>('keys', { required: true })
defineProps<{
  savedMode: CipherRecoveryMode
  stats?: CipherRecoveryStats
  groups: { id: number; name: string }[]
  groupsLoaded: boolean
}>()
defineEmits<{ rollback: [] }>()
const { t, te } = useI18n()
const prefix = 'admin.settings.openaiCollaboration.cipher.'
function decisionLabel(key: string) {
  const action = key.replace(/^observe_/, '')
  const label = te(prefix + 'decisions.' + action) ? t(prefix + 'decisions.' + action) : action
  return key.startsWith('observe_') ? t(prefix + 'observed', { label }) : label
}
</script>

<template>
  <div class="space-y-4 border-t border-gray-100 pt-5 text-sm text-gray-700 dark:border-dark-700 dark:text-gray-300">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h3 class="text-base font-semibold text-gray-900 dark:text-white">{{ t(prefix + 'title') }}</h3>
      <span class="rounded-md bg-gray-100 px-2 py-1 text-xs dark:bg-dark-800">
        {{ t(prefix + 'saved', { mode: t(prefix + 'modes.' + savedMode) }) }}
      </span>
      <button v-if="savedMode === 'restore' || downgrades(savedMode)" type="button" class="btn btn-secondary" data-test="cipher-rollback" @click="$emit('rollback')">{{ t(prefix + 'rollback') }}</button>
    </div>
    <p>{{ t(prefix + 'scope') }}</p>
    <label class="block">
      <span class="font-medium">{{ t(prefix + 'level') }}</span>
      <select v-model="draft.mode" class="input mt-1" data-test="cipher-mode" @change="!downgrades(draft.mode) && (draft.allow_empty_summary = false)">
        <option v-for="mode in modes" :key="mode" :value="mode">{{ t(prefix + 'modes.' + mode) }}</option>
      </select>
    </label>
    <p class="rounded-lg bg-gray-50 p-3 dark:bg-dark-900">{{ t(prefix + 'help.' + draft.mode) }}</p>
    <template v-if="draft.mode !== 'off'">
      <fieldset :disabled="!groupsLoaded">
        <legend class="font-medium">{{ t(prefix + 'groups') }}</legend>
        <div class="mt-2 grid max-h-48 gap-2 overflow-auto sm:grid-cols-2">
          <label v-for="group in groups" :key="group.id" class="flex min-w-0 items-center gap-2 rounded-lg border border-gray-200 px-3 py-2 dark:border-dark-700">
            <input v-model="draft.group_ids" type="checkbox" class="rounded text-primary-600" :value="group.id" :data-test="'cipher-group-' + group.id" />
            <span class="break-words">{{ group.name }}</span><span class="ml-auto">#{{ group.id }}</span>
          </label>
        </div>
      </fieldset>
      <label class="block">
        <span class="font-medium">{{ t(prefix + 'keys') }}</span>
        <input v-model="keys" autocomplete="off" class="input mt-1 font-mono" data-test="cipher-keys" placeholder="12, 34" aria-describedby="cipher-keys-hint" />
      </label>
      <p id="cipher-keys-hint" class="text-sm text-gray-600 dark:text-gray-400">{{ t(prefix + 'keysHint') }}</p>
      <button v-if="draft.mode === 'protect' && draft.targets.length" type="button" class="btn btn-secondary" data-test="cipher-clear-targets" @click="draft.targets = []">
        {{ t(prefix + 'clearTargets') }}
      </button>
      <template v-if="downgrades(draft.mode)">
        <p class="rounded-lg bg-amber-50 p-3 text-amber-800 dark:bg-amber-950/30 dark:text-amber-200">{{ t(prefix + 'risk') }}</p>
        <fieldset class="space-y-3">
          <legend class="font-medium">{{ t(prefix + 'targets') }}</legend>
          <div v-for="(row, index) in draft.targets" :key="index" class="grid items-end gap-2 sm:grid-cols-[1fr_2fr_1fr_auto]">
            <label>{{ t(prefix + 'account') }}
              <input v-model.number="row.account_id" type="number" min="1" step="1" class="input mt-1" data-test="cipher-account" />
            </label>
            <label>{{ t(prefix + 'model') }}
              <input v-model.trim="row.model" class="input mt-1" data-test="cipher-model" maxlength="256" />
            </label>
            <label>store
              <select v-model="row.store" class="input mt-1" data-test="cipher-store">
                <option value="false">false</option><option value="true">true</option>
                <option value="unset">{{ t(prefix + 'unset') }}</option>
              </select>
            </label>
            <button type="button" class="btn btn-secondary" @click="draft.targets.splice(index, 1)">{{ t(prefix + 'remove') }}</button>
          </div>
          <button type="button" data-test="cipher-add" class="btn btn-secondary" @click="draft.targets.push({account_id: 0, model: '', store: 'false'})">{{ t(prefix + 'add') }}</button>
        </fieldset>
        <div class="flex items-start justify-between gap-4">
          <div><p id="cipher-empty" class="font-medium">{{ t(prefix + 'empty') }}</p><p class="mt-1">{{ t(prefix + 'emptyHint') }}</p></div>
          <Toggle v-model="draft.allow_empty_summary" data-test="cipher-empty" aria-labelledby="cipher-empty" />
        </div>
      </template>
    </template>
    <div class="rounded-lg border border-gray-200 p-3 dark:border-dark-700">
      <h4 class="font-medium">{{ t(prefix + 'stats') }}</h4>
      <p v-if="!stats?.failures" class="mt-2">{{ t(prefix + 'none') }}</p>
      <template v-else>
        <dl class="my-3 grid grid-cols-2 gap-3 sm:grid-cols-3">
          <div v-for="field in (['failures','eligible','retries','delivered','restored','empty_summary','rejected'] as const)" :key="field">
            <dt>{{ t(prefix + 'fields.' + field) }}</dt><dd class="text-lg font-semibold tabular-nums">{{ stats[field] ?? '—' }}</dd>
          </div>
        </dl>
        <p v-if="stats.rejected" class="mb-2 text-amber-700 dark:text-amber-300">{{ t(prefix + 'schemaHint') }}</p>
        <details>
          <summary class="cursor-pointer">{{ t(prefix + 'reasons') }}</summary>
          <dl class="mt-2 space-y-1">
            <div v-for="(n, key) in stats.decisions" :key="key" class="flex justify-between gap-2"><dt>{{ decisionLabel(key) }}</dt><dd>{{ n }}</dd></div>
          </dl>
        </details>
      </template>
    </div>
  </div>
</template>
