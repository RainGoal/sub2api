<template>
  <span v-if="verdict || alert" class="inline-flex rounded-md px-2 py-0.5 text-xs font-medium" :class="color">
    {{ t(alert ? 'admin.iqTests.degradationAlert' : label || 'admin.iqTests.verdicts.' + verdict) }}
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { IQVerdict } from '@/api/admin/iqTests'

const props = defineProps<{ verdict?: IQVerdict | '' | null; alert?: boolean; label?: string }>()
const { t } = useI18n()
const color = computed(() => {
  if (props.alert || props.verdict === 'abnormal') return 'bg-red-50 text-red-700 dark:bg-red-900/30 dark:text-red-300'
  if (props.verdict === 'degraded') return 'bg-amber-50 text-amber-800 dark:bg-amber-900/30 dark:text-amber-300'
  if (props.verdict === 'excellent') return 'bg-emerald-50 text-emerald-800 dark:bg-emerald-900/30 dark:text-emerald-300'
  return 'bg-gray-100 text-gray-700 dark:bg-dark-700 dark:text-gray-200'
})
</script>
