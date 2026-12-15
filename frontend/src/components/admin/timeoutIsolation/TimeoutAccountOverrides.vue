<template>
  <section class="space-y-2">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h4 class="font-semibold">{{ label('bindings', { count: Object.keys(overrides).length }) }}</h4>
      <form class="flex gap-2" @submit.prevent="load(1, search)">
        <input v-model.trim="search" type="search" class="input min-w-0" :placeholder="label('accountSearch')"
          :aria-label="label('accountSearch')" />
        <button type="submit" class="btn btn-secondary btn-sm shrink-0" :disabled="loading">{{ t('common.search') }}</button>
      </form>
    </div>
    <p class="text-xs text-gray-600 dark:text-gray-400">{{ label('bindingHint') }}</p>
    <p v-if="loading" role="status">{{ t('common.loading') }}</p>
    <p v-else-if="error" role="alert" class="text-red-700 dark:text-red-400">{{ error }}</p>
    <p v-else-if="!accounts.length" class="text-gray-500 dark:text-gray-400">{{ label('noAccounts') }}</p>
    <ul v-else class="divide-y divide-gray-200 dark:divide-dark-700">
      <li v-for="account in accounts" :key="account.id" class="py-2">
        <label class="flex flex-wrap items-center justify-between gap-2">
          <span class="min-w-0 break-all">{{ account.name }} <span class="text-gray-500 dark:text-gray-400">#{{ account.id }}</span></span>
          <select class="input w-auto max-w-full text-sm" :value="overrides[account.id] ?? ''"
            :name="'override-' + account.id" @change="change(account.id, $event)">
            <option value="">{{ label('inherit') }} · {{ label(isolate ? 'allow' : 'deny') }}</option>
            <option value="allow">{{ label('allow') }}</option>
            <option value="deny">{{ label('deny') }}</option>
          </select>
        </label>
      </li>
    </ul>
    <Pagination v-if="!error && total > size" :page="page" :total="total" :page-size="size"
      :show-page-size-selector="false" @update:page="load($event, applied)" />
  </section>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { TimeoutPolicy } from '@/api/admin/timeoutIsolation'
import Pagination from '@/components/common/Pagination.vue'
import { useTimeoutLabels } from './useTimeoutLabels'

const props = defineProps<{ groupId: number; isolate: boolean }>()
const overrides = defineModel<TimeoutPolicy['overrides']>({ required: true })
const { t } = useI18n()
const { label, message } = useTimeoutLabels()
const size = 10
const page = ref(1)
const total = ref(0)
const search = ref('')
const applied = ref('')
const accounts = ref<{ id: number; name: string }[]>([])
const error = ref('')
const loading = ref(false)

async function load(target: number, query: string) {
  if (loading.value) return
  loading.value = true
  error.value = ''
  try {
    const data = await adminAPI.accounts.list(target, size, {
      group: String(props.groupId), lite: '1', sort_by: 'id', sort_order: 'asc', search: query || undefined
    })
    accounts.value = data.items ?? []
    page.value = target
    total.value = data.total
    applied.value = query
  } catch (err) {
    error.value = message(err)
  } finally {
    loading.value = false
  }
}

function change(id: number, event: Event) {
  const value = (event.target as HTMLSelectElement).value
  const next = { ...overrides.value }
  if (value === 'allow' || value === 'deny') next[id] = value
  else delete next[id]
  overrides.value = next
}

onMounted(() => load(1, ''))
</script>
