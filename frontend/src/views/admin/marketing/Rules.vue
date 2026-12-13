<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { CampaignInput } from '@/api/admin/marketing'
import { localTime, paths, timestamp } from './model'
import UserImport from './UserImport.vue'

const config = defineModel<CampaignInput>({ required: true })
const { t } = useI18n()
const a = computed(() => config.value.audience)
const trigger = computed(() => config.value.trigger)
const freq = computed(() => config.value.frequency)
const lists = ['allow_user_ids', 'exclude_user_ids'] as const
function changeFrequency() {
  const f = freq.value
  f.interval_days = f.type === 'interval' ? 2 : null
  f.max_impressions = f.type === 'once' ? 1 : null
}
function changeTrigger() {
  trigger.value.paths = []
  if (trigger.value.type === 'first_entry') {
    freq.value.type = 'once'
    changeFrequency()
  }
}
</script>

<template>
  <div class="grid gap-4 sm:grid-cols-2">
    <label>{{ t('marketing.name') }}<input v-model.trim="config.name" class="input"></label>
    <label>{{ t('marketing.priority') }}<input v-model.number="config.priority" class="input" type="number"></label>
    <label v-for="key in (['starts_at','ends_at'] as const)" :key="key">{{ t('marketing.' + key) }}
      <input class="input" type="datetime-local" :value="localTime(config[key])" @change="config[key] = timestamp(($event.target as HTMLInputElement).value)">
    </label>
    <label class="sm:col-span-2">{{ t('marketing.audience') }}
      <select v-model="a.type" class="input" @change="a.registered_from = a.registered_to = null">
        <option v-for="key in ['new','all','registered_range']" :key="key" :value="key">{{ t('marketing.' + key) }}</option>
      </select>
    </label>
    <template v-if="a.type === 'registered_range'">
      <label v-for="key in (['registered_from','registered_to'] as const)" :key="key">{{ t('marketing.' + key) }}
        <input type="datetime-local" class="input" :value="localTime(a[key])" @change="a[key] = timestamp(($event.target as HTMLInputElement).value)">
      </label>
    </template>
    <label>{{ t('marketing.trigger') }}
      <select v-model="trigger.type" class="input" @change="changeTrigger">
        <option v-for="key in ['first_entry','login','page']" :key="key" :value="key">{{ t('marketing.' + key) }}</option>
      </select>
    </label>
    <label>{{ t('marketing.delay') }}<input v-model.number="trigger.delay_ms" type="number" class="input" min="0"></label>
    <fieldset v-if="trigger.type === 'page'" class="flex flex-wrap gap-3 sm:col-span-2">
      <legend class="mb-2">{{ t('marketing.paths') }}</legend>
      <label v-for="path in paths" :key="path"><input v-model="trigger.paths" type="checkbox" :value="path"> {{ path }}</label>
    </fieldset>
    <label>{{ t('marketing.frequency') }}
      <select v-model="freq.type" class="input" :disabled="trigger.type === 'first_entry'" @change="changeFrequency">
        <option v-for="key in ['once','daily','interval']" :key="key" :value="key">{{ t('marketing.' + key) }}</option>
      </select>
    </label>
    <label>{{ t('marketing.cap') }}
      <input class="input" type="number" :value="freq.max_impressions" min="1" :disabled="freq.type === 'once'"
        @input="freq.max_impressions = ($event.target as HTMLInputElement).valueAsNumber || (($event.target as HTMLInputElement).value ? 0 : null)">
    </label>
    <label v-if="freq.type === 'interval'">{{ t('marketing.days') }}<input v-model.number="freq.interval_days" class="input" type="number" min="1"></label>
    <div class="space-y-3 sm:col-span-2">
      <label><input v-model="a.allowlist_enabled" type="checkbox"> {{ t('marketing.enableAllow') }}</label>
      <p v-if="a.allowlist_enabled && !a.allow_user_ids.length" class="text-amber-700 dark:text-amber-400">{{ t('marketing.allowlist_empty') }}</p>
      <p class="text-xs">{{ t('marketing.listHint') }}</p>
    </div>
    <section v-for="key in lists" :key="key" class="min-w-0 space-y-3">
      <h4 class="font-semibold">{{ t('marketing.' + key) }} · {{ a[key].length }}</h4>
      <UserImport :existing="a[key]" @add="a[key].push(...$event)" />
      <div class="flex max-h-36 flex-wrap gap-1 overflow-auto">
        <button v-for="(id,i) in a[key]" :key="id" class="badge badge-gray" :title="t('marketing.remove')" @click="a[key].splice(i, 1)">#{{ id }} ×</button>
      </div>
    </section>
  </div>
</template>
