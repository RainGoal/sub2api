<template>
  <div class="space-y-2">
    <p class="input-label">{{ t('admin.iqTests.batchAccounts', { count: model.length }) }}</p>
    <div v-if="model.length" class="flex flex-wrap gap-2">
      <button v-for="account in model" :key="account.id" type="button" class="btn btn-secondary btn-sm gap-1"
        @click="toggle(account, false)">
        {{ account.name }}
        <Icon name="x" size="xs" aria-hidden="true" />
      </button>
    </div>
    <p v-if="error" class="text-sm text-red-700 dark:text-red-400" role="alert">{{ error }}</p>
    <p v-else-if="loading" class="text-sm text-gray-500 dark:text-gray-400" role="status">{{ t('common.loading') }}</p>
    <p v-else-if="!accounts.length" class="text-sm text-gray-500 dark:text-gray-400">{{ t('admin.iqTests.batchNoAccounts') }}</p>
    <ul v-else class="grid max-h-52 gap-2 overflow-auto rounded-lg border border-gray-200 p-3 sm:grid-cols-2 dark:border-dark-600">
      <li v-for="account in accounts" :key="account.id">
        <label class="flex items-start gap-2 break-words text-sm">
          <input type="checkbox" class="mt-0.5" :checked="selectedIds.has(account.id)"
            :disabled="model.length >= 6 && !selectedIds.has(account.id)"
            @change="toggle(account, ($event.target as HTMLInputElement).checked)" />
          <span class="min-w-0">{{ account.name }} <span class="whitespace-nowrap text-gray-500 dark:text-gray-400">#{{ account.id }}</span></span>
        </label>
      </li>
    </ul>
    <div v-if="totalPages > 1" class="flex flex-wrap items-center gap-2 text-sm">
      <button type="button" class="btn btn-secondary btn-sm" :disabled="loading || page <= 1" @click="page--">{{ t('admin.iqTests.previous') }}</button>
      <span>{{ page }} / {{ totalPages }}</span>
      <button type="button" class="btn btn-secondary btn-sm" :disabled="loading || page >= totalPages" @click="page++">{{ t('admin.iqTests.next') }}</button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import Icon from '@/components/icons/Icon.vue'
import { extractApiErrorMessage } from '@/utils/apiError'

type AccountOption = { id: number; name: string }
const props = defineProps<{ groupId: number }>()
const model = defineModel<AccountOption[]>({ required: true })
const { t } = useI18n()
const pageSize = 30
const page = ref(1)
const totalPages = ref(0)
const accounts = ref<AccountOption[]>([])
const loading = ref(false)
const error = ref('')
const selectedIds = computed(() => new Set(model.value.map(account => account.id)))

watch(() => [props.groupId, page.value] as const, async ([groupId, currentPage], _, onCleanup) => {
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  loading.value = true
  error.value = ''
  try {
    const data = await adminAPI.accounts.list(currentPage, pageSize, {
      group: String(groupId), lite: '1', sort_by: 'id', sort_order: 'asc'
    }, { signal: controller.signal })
    if (controller.signal.aborted) return
    totalPages.value = Math.ceil(data.total / pageSize)
    if (currentPage > Math.max(1, totalPages.value)) {
      page.value = Math.max(1, totalPages.value)
      return
    }
    accounts.value = data.items ?? []
  } catch (err) {
    if (controller.signal.aborted) return
    error.value = err && typeof err === 'object' && 'status' in err && err.status === 403
      ? t('admin.iqTests.forbidden')
      : extractApiErrorMessage(err, t('admin.iqTests.loadError'))
  } finally {
    if (!controller.signal.aborted) loading.value = false
  }
}, { immediate: true })

function toggle(account: AccountOption, checked: boolean) {
  if (!checked) model.value = model.value.filter(item => item.id !== account.id)
  else if (model.value.length < 6 && !selectedIds.value.has(account.id)) {
    model.value = [...model.value, { id: account.id, name: account.name }]
  }
}
</script>
