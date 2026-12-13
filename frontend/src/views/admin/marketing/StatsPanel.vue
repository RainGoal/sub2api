<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { marketing, marketingError, type Metrics, type Stats } from '@/api/admin/marketing'
import { localTime } from './model'

const props = defineProps<{ id: number }>()
const { t } = useI18n()
const from = ref(localTime(new Date(Date.now() - 29 * 86400000).toISOString()).slice(0, 10))
const to = ref(localTime(new Date().toISOString()).slice(0, 10))
const stats = ref<Stats>()
const busy = ref(false)
const error = ref('')
const keys: (keyof Metrics)[] = ['impressions','impression_users','clicks','click_users','click_rate','closes','close_users','close_rate']
const peak = computed(() => Math.max(1, ...(stats.value?.daily.map(d => d.impressions) ?? [])))
const rows = computed(() => stats.value ? [{ date: t('marketing.summary'), ...stats.value.summary }, ...stats.value.daily] : [])
async function load() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  stats.value = undefined
  try { stats.value = await marketing.stats(props.id, from.value, to.value) }
  catch (e) { error.value = marketingError(e, t) }
  finally { busy.value = false }
}
onMounted(load)
</script>

<template>
  <div class="space-y-4 text-sm">
    <div class="flex flex-wrap items-center gap-2">
      <input v-model="from" type="date" class="input !w-auto" :aria-label="t('marketing.starts_at')" :disabled="busy" @change="stats = undefined">
      <input v-model="to" type="date" class="input !w-auto" :aria-label="t('marketing.ends_at')" :disabled="busy" @change="stats = undefined">
      <button class="btn btn-secondary" :disabled="busy || !from || !to || from > to" @click="load">{{ t('marketing.search') }}</button>
    </div>
    <p>{{ t('marketing.statsHint') }}</p>
    <p v-if="error" class="text-red-500" role="alert">{{ error }}</p>
    <p v-if="busy">{{ t('marketing.loading') }}</p>
    <div v-if="stats" class="overflow-auto">
      <table class="w-full whitespace-nowrap text-right tabular-nums">
        <thead><tr><th>{{ t('marketing.date') }}</th><th v-for="key in keys" :key="key">{{ t('marketing.' + key) }}</th></tr></thead>
        <tbody>
          <tr v-for="(row,i) in rows" :key="row.date" class="border-t dark:border-dark-700" :class="{ 'font-bold': !i }">
            <td>{{ row.date }}</td>
            <td v-for="key in keys" :key="key" class="relative">
              <span v-if="i && key === 'impressions'" class="absolute bottom-0 left-0 h-1 bg-primary-500" :style="{width: row.impressions / peak * 100 + '%'}" />
              {{ key.endsWith('_rate') ? (row[key] * 100).toFixed(2) + '%' : row[key] }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>
<style scoped>
th,td { padding: 10px; }
</style>
