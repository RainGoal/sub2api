<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { Target } from '@/api/admin/marketing'
import { internalPaths, safeTarget } from './model'

const model = defineModel<Target | null>({ required: true })
defineProps<{ optional?: boolean }>()
const { t } = useI18n()
function choose(event: Event) {
  const type = (event.target as HTMLSelectElement).value
  model.value = type === 'community' ? { type } : type === 'internal' ? { type, url: internalPaths[0] }
    : type === 'external' ? { type, url: '' } : null
}
</script>

<template>
  <div class="flex flex-wrap gap-2">
    <select :value="model?.type ?? ''" class="input min-w-32 flex-1" :aria-label="t('marketing.action')" @change="choose">
      <option v-if="optional" value="">{{ t('marketing.none') }}</option>
      <option v-for="key in ['community','internal','external']" :key="key" :value="key">{{ t('marketing.' + key) }}</option>
    </select>
    <select v-if="model?.type === 'internal'" v-model="model.url" class="input min-w-32 flex-1" :aria-label="t('marketing.internal')">
      <option v-for="path in internalPaths" :key="path">{{ path }}</option>
    </select>
    <input v-if="model?.type === 'external'" v-model.trim="model.url" type="url" class="input" placeholder="https://" :aria-label="t('marketing.external')">
    <p v-if="model && !safeTarget(model)" class="text-red-500">{{ t('marketing.unsafe') }}</p>
  </div>
</template>
