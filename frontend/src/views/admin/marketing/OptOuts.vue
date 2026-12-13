<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { marketing, marketingError, type Account } from '@/api/admin/marketing'
import { useAppStore } from '@/stores/app'
import UserImport from './UserImport.vue'

const { t } = useI18n()
const app = useAppStore()
const search = ref('')
const busy = ref(false)
const users = ref<Account[]>([])
const page = ref(1)
const pages = ref(1)
const error = ref('')
const pending = ref<number[]>([])
async function load(n: number) {
  busy.value = true
  error.value = ''
  try {
    const result = await marketing.optOuts(n, search.value.trim())
    users.value = result.items
    pages.value = result.pages
    page.value = result.page
  } catch (e) { error.value = marketingError(e, t) }
  finally { busy.value = false }
}
async function set(ids: number[], value: boolean) {
  if (busy.value) return
  pending.value = value ? ids : []
  busy.value = true
  try {
    await marketing.setOptOut(ids, value)
    pending.value = []
    app.showSuccess(t('marketing.saved'))
    await load(1)
  } catch (e) { error.value = marketingError(e, t) }
  finally { busy.value = false }
}
onMounted(() => load(1))
</script>

<template>
  <div class="space-y-4 text-sm">
    <p>{{ t('marketing.globalHint') }}</p>
    <UserImport :disabled="busy" @add="set($event, true)" />
    <button v-if="pending.length && !busy" class="btn btn-secondary" @click="set(pending, true)">{{ t('marketing.retry') }} · {{ pending.length }}</button>
    <div class="flex gap-2 border-t pt-4 dark:border-dark-600">
      <input v-model="search" :disabled="busy" class="input" :placeholder="t('marketing.user')" @keyup.enter="load(1)">
      <button :disabled="busy" class="btn btn-secondary" @click="load(1)">{{ t('marketing.search') }}</button>
    </div>
    <p v-if="error" class="text-red-500" role="alert">{{ error }}</p>
    <p v-else-if="busy">{{ t('marketing.loading') }}</p>
    <p v-else-if="!users.length">{{ t('marketing.empty') }}</p>
    <div v-for="u in users" :key="u.id" class="flex items-center justify-between gap-2">
      <span class="break-all">#{{ u.id }} · {{ u.email }}</span>
      <button :disabled="busy" class="btn btn-secondary shrink-0" @click="set([u.id], false)">{{ t('marketing.remove') }}</button>
    </div>
    <div v-if="pages > 1" class="flex items-center justify-end gap-3">
      <button class="btn btn-secondary" :disabled="busy || page <= 1" @click="load(page - 1)">‹</button>
      {{ page }} / {{ pages }}
      <button class="btn btn-secondary" :disabled="busy || page >= pages" @click="load(page + 1)">›</button>
    </div>
  </div>
</template>
