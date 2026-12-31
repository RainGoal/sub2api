<template>
  <div class="space-y-3" data-testid="sampling-editor">
    <p class="text-sm text-gray-500 dark:text-gray-400">
      {{ t('admin.settings.rectifier.matchHint') }}
    </p>
    <div
      v-for="(rule, index) in rules"
      :key="index"
      class="space-y-3 rounded-lg border border-gray-200 bg-gray-50 p-4 dark:border-dark-600 dark:bg-dark-800"
    >
      <div class="flex items-center justify-between gap-2">
        <h3 class="text-sm font-medium text-gray-800 dark:text-gray-100">
          {{ t('admin.settings.rectifier.rule', { index: index + 1 }) }}
        </h3>
        <button
          type="button"
          class="btn btn-ghost btn-xs text-red-600 dark:text-red-400"
          :aria-label="t('admin.settings.rectifier.deleteRule', { index: index + 1 })"
          @click="rules = rules.filter((_, i) => i !== index)"
        >
          {{ t('common.delete') }}
        </button>
      </div>
      <div class="grid gap-3 lg:grid-cols-2">
        <label class="min-w-0">
          <span class="input-label">{{ t('admin.settings.rectifier.model') }}</span>
          <input
            v-model="rule.model"
            class="input w-full font-mono text-sm"
            spellcheck="false"
            maxlength="256"
            placeholder="claude-opus-*"
            data-testid="sampling-model"
            @keydown.enter.prevent
          />
        </label>
        <fieldset class="min-w-0">
          <legend class="input-label">{{ t('admin.settings.rectifier.remove') }}</legend>
          <div class="flex min-h-10 flex-wrap items-center gap-x-4 gap-y-2">
            <label v-for="field in fields" :key="field" class="flex cursor-pointer items-center gap-2 text-sm">
              <input v-model="rule.remove" type="checkbox" :value="field" class="rounded border-gray-300 text-primary-600 dark:border-dark-500" />
              <code>{{ field }}</code>
            </label>
          </div>
        </fieldset>
      </div>
      <div class="flex flex-wrap items-center gap-3 text-sm">
        <span class="font-medium text-gray-700 dark:text-gray-300">{{ t('admin.settings.rectifier.scope') }}</span>
        <div class="inline-flex rounded-lg border border-gray-200 p-0.5 dark:border-dark-600">
          <button
            v-for="option in scopes"
            :key="option.label"
            type="button"
            class="rounded-md px-3 py-1.5 text-xs font-medium"
            :class="rule.allGroups === option.all
              ? 'bg-white text-primary-700 shadow-sm dark:bg-dark-600 dark:text-primary-300'
              : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-white'"
            :aria-pressed="rule.allGroups === option.all"
            :data-testid="option.all ? 'sampling-all' : 'sampling-selected'"
            @click="rule.allGroups = option.all"
          >
            {{ t(option.label) }}
          </button>
        </div>
      </div>
      <template v-if="!rule.allGroups">
        <p v-if="groupsLoading" class="text-sm text-gray-500">{{ t('common.loading') }}</p>
        <div v-else-if="groupsError" class="flex items-center gap-2 text-sm text-red-600 dark:text-red-400">
          {{ t('admin.settings.rectifier.groupsFailed') }}
          <button type="button" class="btn btn-secondary btn-xs" @click="emit('retry')">
            {{ t('admin.settings.rectifier.retry') }}
          </button>
        </div>
        <GroupSelector
          v-else
          v-model="rule.group_ids"
          :groups="groups"
          class="max-sm:[&_.grid]:grid-cols-1 max-sm:[&_.col-span-2]:col-span-1"
        />
      </template>
      <p v-if="samplingRuleIssue(rule)" class="text-sm text-amber-700 dark:text-amber-400" role="alert">
        {{ t(samplingRuleIssue(rule)) }}
      </p>
    </div>
    <div class="flex flex-wrap items-center gap-2">
      <button type="button" class="btn btn-secondary btn-sm" data-testid="sampling-add" :disabled="rules.length >= 50" @click="addRule('')">
        <Icon name="plus" size="sm" class="mr-1" />
        {{ t('admin.settings.rectifier.addRule') }}
      </button>
      <button
        type="button"
        class="btn btn-ghost btn-sm text-primary-600 dark:text-primary-400"
        data-testid="sampling-opus"
        :disabled="rules.length >= 50"
        @click="addRule('claude-opus-5-6')"
      >
        {{ t('admin.settings.rectifier.opusPreset') }}
      </button>
    </div>
    <p v-if="!rules.length" class="text-sm text-gray-500 dark:text-gray-400">{{ t('admin.settings.rectifier.empty') }}</p>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { AdminGroup } from '@/types'
import GroupSelector from '@/components/common/GroupSelector.vue'
import Icon from '@/components/icons/Icon.vue'
import { samplingRuleDraft, samplingRuleIssue, type SamplingRuleDraft } from './samplingRules'

const { t } = useI18n()
defineProps<{ groups: AdminGroup[], groupsLoading: boolean, groupsError: boolean }>()
const emit = defineEmits<{ retry: [] }>()
const rules = defineModel<SamplingRuleDraft[]>({ required: true })
const fields = ['temperature', 'top_p', 'top_k'] as const
const scopes = [
  { all: true, label: 'admin.settings.rectifier.allGroups' },
  { all: false, label: 'admin.settings.rectifier.selectedGroups' }
]

function addRule(model: string) {
  rules.value = [...rules.value, samplingRuleDraft({ model, group_ids: [], remove: ['temperature'] })]
}
</script>
