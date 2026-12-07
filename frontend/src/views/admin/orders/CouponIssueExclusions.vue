<template>
  <div class="space-y-2 rounded-lg border border-amber-200 bg-amber-50/55 p-3 dark:border-amber-800/70 dark:bg-amber-900/15">
    <h4 class="text-sm font-medium text-amber-900 dark:text-amber-300">{{ t('admin.coupons.issue.picker.excludeTitle') }}</h4>
    <ul v-if="users.length || identifiers.length" class="flex max-h-28 flex-wrap gap-1.5 overflow-auto">
      <li v-for="user in users" :key="user.id" class="min-w-0">
        <button
          type="button"
          class="inline-flex max-w-full items-center gap-1 rounded border border-amber-300 px-1.5 py-0.5 text-xs font-medium text-amber-900 hover:bg-amber-100 dark:border-amber-700 dark:text-amber-200 dark:hover:bg-amber-900/50"
          :aria-label="t('admin.coupons.issue.picker.restore', { email: user.email })"
          @click="emit('restoreUser', user)"
        >
          <span class="min-w-0 truncate">{{ user.email }}</span>
          <Icon name="x" size="xs" class="shrink-0" />
        </button>
      </li>
      <li v-for="identifier in identifiers" :key="identifier" class="min-w-0">
        <button
          type="button"
          class="inline-flex max-w-full items-center gap-1 rounded border border-amber-300 px-1.5 py-0.5 text-xs font-medium text-amber-900 hover:bg-amber-100 dark:border-amber-700 dark:text-amber-200 dark:hover:bg-amber-900/50"
          :aria-label="t('admin.coupons.issue.picker.restore', { email: identifier })"
          @click="emit('restoreIdentifier', identifier)"
        >
          <span class="min-w-0 truncate">{{ identifier }}</span>
          <Icon name="x" size="xs" class="shrink-0" />
        </button>
      </li>
    </ul>
    <div class="grid gap-2 sm:grid-cols-2">
      <label class="block min-w-0">
        <span class="input-label">{{ t('admin.coupons.issue.picker.excludeInput') }}</span>
        <textarea
          v-model="paste"
          rows="2"
          class="input resize-y"
          :placeholder="t('admin.coupons.issue.identifiersPlaceholder')"
        ></textarea>
      </label>
      <div class="min-w-0">
        <label class="block">
          <span class="input-label">{{ t('admin.coupons.issue.picker.excludeSearch') }}</span>
          <input
            v-model="keyword"
            type="search"
            class="input"
            :placeholder="t('admin.coupons.issue.picker.keywordPlaceholder')"
            autocomplete="off"
          />
        </label>
        <div v-if="keyword.trim()" class="mt-1 max-h-28 overflow-auto rounded border border-gray-200 bg-white dark:border-dark-700 dark:bg-dark-900">
          <p v-if="loading" class="px-2 py-1 text-xs text-gray-500" role="status">{{ t('common.loading') }}</p>
          <p v-else-if="error" class="px-2 py-1 text-xs text-red-600 dark:text-red-400" role="alert">{{ error }}</p>
          <p v-else-if="!matches.length" class="px-2 py-1 text-xs text-gray-500" role="status">{{ t('admin.coupons.issue.picker.noCandidates') }}</p>
          <button
            v-for="user in matches"
            v-else
            :key="user.id"
            type="button"
            class="flex w-full justify-between gap-2 px-2 py-1 text-left text-xs hover:bg-gray-100 dark:hover:bg-dark-700"
            @click="addResult(user)"
          >
            <span class="min-w-0 truncate">{{ user.email }}</span>
            <span class="shrink-0 text-gray-500">#{{ user.id }}</span>
          </button>
        </div>
      </div>
    </div>
    <button type="button" class="btn btn-secondary btn-sm" :disabled="!paste.trim()" @click="emit('addIdentifiers')">
      {{ t('admin.coupons.issue.picker.addExclusions') }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminCouponsAPI, type CouponIssueCandidate } from '@/api/admin/coupons'
import Icon from '@/components/icons/Icon.vue'
import { couponErrorMessage } from './couponDisplay'

const props = defineProps<{
  templateId: number
  users: CouponIssueCandidate[]
  identifiers: string[]
  isExcluded: (user: CouponIssueCandidate) => boolean
}>()
const paste = defineModel<string>({ required: true })
const emit = defineEmits<{
  addIdentifiers: []
  addUser: [user: CouponIssueCandidate]
  restoreUser: [user: CouponIssueCandidate]
  restoreIdentifier: [identifier: string]
}>()
const { t } = useI18n()
const keyword = ref('')
const items = ref<CouponIssueCandidate[]>([])
const loading = ref(false)
const error = ref('')
const matches = computed(() => items.value.filter(user => !props.isExcluded(user)))

watch(keyword, (value, _previous, onCleanup) => {
  items.value = []
  error.value = ''
  const query = value.trim()
  loading.value = Boolean(query)
  if (!query) return

  const controller = new AbortController()
  const timer = setTimeout(async () => {
    try {
      const { data } = await adminCouponsAPI.listIssueCandidates(props.templateId, {
        keyword: query, page: 1, page_size: 10, eligible_only: false,
      }, controller.signal)
      if (!controller.signal.aborted) items.value = data.items
    } catch (err) {
      if (!controller.signal.aborted) error.value = couponErrorMessage(err, t, t('admin.coupons.issue.picker.candidatesError'))
    } finally {
      if (!controller.signal.aborted) loading.value = false
    }
  }, 250)
  onCleanup(() => {
    clearTimeout(timer)
    controller.abort()
  })
})

function addResult(user: CouponIssueCandidate) {
  emit('addUser', user)
  keyword.value = ''
}
</script>
