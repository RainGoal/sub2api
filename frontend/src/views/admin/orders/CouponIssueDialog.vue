<template>
  <BaseDialog
    :show="open"
    :title="t('admin.coupons.issue.title')"
    width="wide"
    :show-close-button="!pending"
    :close-on-escape="!pending"
    @close="close"
  >
    <div v-if="template" class="grid gap-6 md:grid-cols-[minmax(0,1fr)_minmax(0,0.72fr)]">
      <fieldset :disabled="Boolean(pending) || confirmAll" class="min-w-0 space-y-5">
        <div
          class="grid grid-cols-2 gap-1 rounded-lg bg-gray-100 p-1 dark:bg-dark-700"
          role="tablist"
          :aria-label="t('admin.coupons.issue.target')"
        >
          <button
            v-for="target in targets"
            :id="`${id}-tab-${target}`"
            :key="target"
            type="button"
            role="tab"
            class="rounded-md px-2 py-2 text-sm font-medium focus-visible:outline-primary-500"
            :class="targetType === target
              ? 'bg-white text-primary-700 shadow-sm dark:bg-dark-600 dark:text-primary-300'
              : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-gray-100'"
            :aria-selected="targetType === target"
            :aria-controls="`${id}-panel-${target}`"
            :tabindex="targetType === target ? 0 : -1"
            @click="targetType = target"
            @keydown="changeTab"
          >
            {{ t(`admin.coupons.issue.targets.${target}`) }}
          </button>
        </div>

        <div
          v-show="targetType === 'specific_users'"
          :id="`${id}-panel-specific_users`"
          :aria-labelledby="`${id}-tab-specific_users`"
          class="space-y-4"
          role="tabpanel"
        >
          <div>
            <label :for="`${id}-search`" class="input-label">{{ t('admin.coupons.issue.search') }}</label>
            <div v-if="selectedUsers.length" class="mb-2 flex flex-wrap gap-1.5">
              <button
                v-for="user in selectedUsers"
                :key="user.id"
                type="button"
                class="inline-flex max-w-full items-center gap-1.5 rounded-md bg-primary-50 px-2 py-1 text-xs text-primary-700 hover:bg-primary-100 dark:bg-primary-900/30 dark:text-primary-300 dark:hover:bg-primary-900/60"
                :aria-label="t('admin.coupons.issue.removeUser', { email: user.email })"
                @click="selectedUsers = selectedUsers.filter(selected => selected.id !== user.id)"
              >
                <span class="truncate">{{ user.email }}</span>
                <Icon name="x" size="xs" class="shrink-0" />
              </button>
            </div>
            <input
              :id="`${id}-search`"
              v-model="searchQuery"
              type="search"
              class="input"
              autocomplete="off"
              :placeholder="t('admin.coupons.issue.searchPlaceholder')"
            />
            <div
              v-if="searchQuery.trim()"
              class="mt-1 max-h-36 overflow-y-auto rounded-lg border border-gray-200 dark:border-dark-600"
              :aria-busy="searchLoading"
            >
              <p v-if="searchLoading" class="px-3 py-2 text-sm text-gray-500 dark:text-gray-400" role="status">
                {{ t('common.loading') }}
              </p>
              <p v-else-if="searchError" class="px-3 py-2 text-sm text-red-600 dark:text-red-400" role="alert">
                {{ searchError }}
              </p>
              <p v-else-if="!availableUsers.length" class="px-3 py-2 text-sm text-gray-500 dark:text-gray-400" role="status">
                {{ t('admin.coupons.issue.searchEmpty') }}
              </p>
              <template v-else>
                <button
                  v-for="user in availableUsers"
                  :key="user.id"
                  type="button"
                  class="flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-sm text-gray-800 hover:bg-gray-100 dark:text-gray-100 dark:hover:bg-dark-700"
                  @click="selectUser(user)"
                >
                  <span class="min-w-0 truncate">{{ user.email }}</span>
                  <span class="shrink-0 text-xs text-gray-500 dark:text-gray-400">#{{ user.id }}</span>
                </button>
              </template>
            </div>
          </div>
          <div>
            <label :for="`${id}-identifiers`" class="input-label">{{ t('admin.coupons.issue.identifiers') }}</label>
            <textarea
              :id="`${id}-identifiers`"
              v-model="identifiersText"
              rows="2"
              class="input resize-y"
              :placeholder="t('admin.coupons.issue.identifiersPlaceholder')"
            ></textarea>
          </div>
        </div>
        <div
          v-show="targetType === 'all_active_users'"
          :id="`${id}-panel-all_active_users`"
          :aria-labelledby="`${id}-tab-all_active_users`"
          class="rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-sm text-amber-900 dark:border-amber-800/60 dark:bg-amber-900/20 dark:text-amber-300"
          role="tabpanel"
          tabindex="0"
        >
          {{ t('admin.coupons.issue.allHint') }}
        </div>

        <div>
          <label :for="`${id}-note`" class="input-label">{{ t('admin.coupons.issue.grantNote') }}</label>
          <textarea
            :id="`${id}-note`"
            v-model="grantNote"
            rows="3"
            class="input resize-y"
            :aria-describedby="`${id}-note-count`"
            :aria-invalid="noteLength > noteLimit"
          ></textarea>
          <p
            :id="`${id}-note-count`"
            class="mt-1 text-right text-xs tabular-nums"
            :class="noteLength > noteLimit ? 'text-red-600 dark:text-red-400' : 'text-gray-500 dark:text-gray-400'"
          >
            {{ t('admin.coupons.issue.noteCount', { count: noteLength, max: noteLimit }) }}
          </p>
          <div class="mt-2 flex flex-wrap gap-1.5">
            <button
              v-for="example in examples"
              :key="example"
              type="button"
              class="rounded-full border border-gray-200 px-2.5 py-1 text-xs text-gray-600 hover:border-primary-400 hover:text-primary-700 dark:border-dark-600 dark:text-gray-300 dark:hover:border-primary-500 dark:hover:text-primary-300"
              @click="grantNote = t(`admin.coupons.issue.examples.${example}.note`)"
            >
              {{ t(`admin.coupons.issue.examples.${example}.label`) }}
            </button>
          </div>
        </div>

        <div class="border-t border-gray-200 pt-4 dark:border-dark-700">
          <label :for="`${id}-remark`" class="input-label">{{ t('admin.coupons.issue.remark') }}</label>
          <textarea :id="`${id}-remark`" v-model="remark" rows="2" class="input resize-y"></textarea>
        </div>
      </fieldset>

      <section class="min-w-0">
        <h4 class="mb-2 text-sm font-medium text-gray-700 dark:text-gray-300">
          {{ t('admin.coupons.issue.ticket') }}
        </h4>
        <div class="overflow-hidden rounded-xl border border-primary-200 bg-primary-50 dark:border-primary-800 dark:bg-primary-900/20">
          <div class="p-4">
            <div class="flex items-start justify-between gap-3">
              <p class="min-w-0 break-words text-sm font-semibold text-gray-900 dark:text-gray-100">{{ template.name }}</p>
              <Icon name="gift" size="md" class="shrink-0 text-primary-600 dark:text-primary-400" />
            </div>
            <p class="mt-3 break-words text-2xl font-bold tabular-nums tracking-tight text-primary-800 dark:text-primary-300">
              {{ formatCouponDiscount(template, t, locale) }}
            </p>
            <div class="mt-2 space-y-0.5 break-words text-xs text-gray-700 dark:text-gray-300">
              <p>{{ t(`admin.coupons.scope.${template.scope}`) }}</p>
              <p v-if="template.plan_names?.length">{{ template.plan_names.join(' · ') }}</p>
              <p v-if="template.max_discount_amount != null && template.currency !== 'ANY'">
                {{ t('admin.coupons.issue.ticketCap', { amount: formatPaymentAmount(template.max_discount_amount, template.currency, locale) }) }}
              </p>
              <p v-if="template.min_order_amount > 0 && template.currency !== 'ANY'">
                {{ t('admin.coupons.issue.ticketMinimum', { amount: formatPaymentAmount(template.min_order_amount, template.currency, locale) }) }}
              </p>
              <p v-if="template.validity_type === 'relative_days'">
                {{ t('admin.coupons.issue.ticketDays', { count: template.valid_days }) }}
              </p>
              <p v-else>{{ validityDates || t('admin.coupons.alwaysValid') }}</p>
            </div>
          </div>
          <div class="relative border-t border-dashed border-primary-300 px-4 py-3 dark:border-primary-700">
            <span aria-hidden="true" class="absolute -left-2 -top-2 h-4 w-4 rounded-full border border-primary-200 bg-white dark:border-primary-800 dark:bg-dark-800"></span>
            <span aria-hidden="true" class="absolute -right-2 -top-2 h-4 w-4 rounded-full border border-primary-200 bg-white dark:border-primary-800 dark:bg-dark-800"></span>
            <p v-if="grantNote.trim()" class="whitespace-pre-wrap break-words text-sm text-gray-800 dark:text-gray-200">
              {{ grantNote.trim() }}
            </p>
            <p v-else class="text-sm text-gray-500 dark:text-gray-400">{{ t('admin.coupons.issue.ticketNoNote') }}</p>
          </div>
        </div>
      </section>
    </div>

    <div
      v-if="preview"
      aria-live="polite"
      class="mt-6 rounded-lg border border-gray-200 bg-gray-50 px-4 py-3 dark:border-dark-700 dark:bg-dark-900/50"
    >
      <dl class="grid grid-cols-2 gap-x-4 gap-y-3 text-sm sm:grid-cols-4">
        <div v-for="stat in previewStats" :key="stat.key">
          <dt class="text-xs text-gray-600 dark:text-gray-400">{{ t(`admin.coupons.issue.stats.${stat.key}`) }}</dt>
          <dd class="mt-1 font-semibold tabular-nums text-gray-900 dark:text-gray-100">{{ stat.value }}</dd>
        </div>
      </dl>
      <div v-if="preview.missing_identifiers?.length" class="mt-3 border-t border-gray-200 pt-3 text-sm dark:border-dark-700">
        <p class="font-medium text-amber-800 dark:text-amber-300">{{ t('admin.coupons.issue.missing') }}</p>
        <ul class="mt-1 flex max-h-24 flex-wrap gap-1 overflow-y-auto text-xs text-gray-700 dark:text-gray-300">
          <li
            v-for="identifier in preview.missing_identifiers"
            :key="identifier"
            class="max-w-full break-all rounded border border-gray-200 px-1.5 py-0.5 dark:border-dark-600"
          >
            {{ identifier }}
          </li>
        </ul>
      </div>
      <p v-if="preview.issued_count === 0" class="mt-3 text-sm text-amber-800 dark:text-amber-300">
        {{ t('admin.coupons.issue.noneEligible') }}
      </p>
    </div>
    <p v-if="requestError" class="mt-4 text-sm text-red-600 dark:text-red-400" role="alert">{{ requestError }}</p>

    <template #footer>
      <div class="flex flex-wrap justify-end gap-2">
        <button type="button" class="btn btn-secondary" :disabled="Boolean(pending)" @click="close">
          {{ t('common.cancel') }}
        </button>
        <button type="button" class="btn btn-secondary" :disabled="!canPreview" @click="runPreview">
          {{ t(pending === 'preview' ? 'common.loading' : 'admin.coupons.issue.preview') }}
        </button>
        <button type="button" class="btn btn-primary" :disabled="!canIssue" @click="askToIssue">
          {{ t(pending === 'issue' ? 'common.loading' : 'admin.coupons.issue.submit') }}
        </button>
      </div>
    </template>
  </BaseDialog>

  <ConfirmDialog
    :show="open && confirmAll"
    :title="t('admin.coupons.issue.confirmAllTitle')"
    :message="t('admin.coupons.issue.confirmAllMessage', { count: preview?.issued_count ?? 0 })"
    :confirm-text="t('admin.coupons.issue.confirmAll')"
    @cancel="confirmAll = false"
    @confirm="submitIssue"
  />
</template>

<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  adminCouponsAPI,
  type AdminCouponTemplate,
  type CouponIssueInput,
  type CouponIssuePreview,
  type CouponIssueResult,
  type CouponIssueTarget,
} from '@/api/admin/coupons'
import { searchUsers, type SimpleUser } from '@/api/admin/usage'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { formatPaymentAmount } from '@/components/payment/currency'
import { useAppStore } from '@/stores/app'
import { formatDateTimeToMinute } from '@/utils/format'
import { couponErrorMessage, formatCouponDiscount } from './couponDisplay'

const props = defineProps<{ open: boolean; template: AdminCouponTemplate | null }>()
const emit = defineEmits<{ close: []; issued: [result: CouponIssueResult] }>()
const { t, locale } = useI18n()
const appStore = useAppStore()
const id = useId()
const targets: CouponIssueTarget[] = ['specific_users', 'all_active_users']
const examples = ['thanks', 'apology', 'loyalty'] as const
const noteLimit = 200

const targetType = ref<CouponIssueTarget>('specific_users')
const selectedUsers = ref<SimpleUser[]>([])
const searchQuery = ref('')
const searchResults = ref<SimpleUser[]>([])
const searchLoading = ref(false)
const searchError = ref('')
const identifiersText = ref('')
const grantNote = ref('')
const remark = ref('')
const preview = ref<CouponIssuePreview | null>(null)
const requestError = ref('')
const pending = ref<'preview' | 'issue' | null>(null)
const confirmAll = ref(false)
let dialogRevision = 0

const availableUsers = computed(() =>
  searchResults.value.filter(user => !user.deleted && !selectedUsers.value.some(selected => selected.id === user.id))
)
const identifiers = computed(() => [...new Set(
  identifiersText.value.split(/[,，\r\n]+/).map(value => value.trim()).filter(Boolean)
)])
const noteLength = computed(() => Array.from(grantNote.value).length)
const payload = computed<CouponIssueInput>(() => {
  const data: CouponIssueInput = {
    target_type: targetType.value,
    grant_note: grantNote.value.trim(),
    remark: remark.value.trim(),
  }
  if (targetType.value === 'specific_users') {
    data.user_ids = selectedUsers.value.map(user => user.id)
    data.identifiers = identifiers.value
  }
  return data
})
const canPreview = computed(() => props.open && props.template?.status === 'active' && !pending.value &&
  !confirmAll.value && noteLength.value <= noteLimit &&
  (targetType.value === 'all_active_users' || selectedUsers.value.length > 0 || identifiers.value.length > 0))
const canIssue = computed(() => canPreview.value && (preview.value?.issued_count ?? 0) > 0)
const previewStats = computed(() => preview.value ? [
  { key: 'requested', value: preview.value.requested_count },
  { key: 'eligible', value: preview.value.issued_count },
  { key: 'limit', value: preview.value.max_per_user_count },
  { key: 'inactive', value: preview.value.inactive_count },
] : [])
const validityDates = computed(() => [
  formatDateTimeToMinute(props.template?.valid_from, locale.value),
  formatDateTimeToMinute(props.template?.valid_until, locale.value),
].filter(Boolean).join(' – '))

watch([() => props.open, () => props.template?.id], () => {
  dialogRevision += 1
  targetType.value = 'specific_users'
  selectedUsers.value = []
  searchQuery.value = ''
  identifiersText.value = ''
  grantNote.value = ''
  remark.value = ''
  preview.value = null
  requestError.value = ''
  pending.value = null
  confirmAll.value = false
})

watch(payload, () => {
  preview.value = null
  requestError.value = ''
  confirmAll.value = false
}, { flush: 'sync' })

watch([searchQuery, targetType, () => props.open], ([query, target, open], _previous, onCleanup) => {
  searchResults.value = []
  searchError.value = ''
  const keyword = query.trim()
  searchLoading.value = Boolean(open && target === 'specific_users' && keyword)
  if (!searchLoading.value) return

  let current = true
  const timer = setTimeout(async () => {
    try {
      const users = await searchUsers(keyword)
      if (current) searchResults.value = users
    } catch (error) {
      if (current) searchError.value = couponErrorMessage(error, t, t('admin.coupons.issue.searchError'))
    } finally {
      if (current) searchLoading.value = false
    }
  }, 250)
  onCleanup(() => {
    current = false
    clearTimeout(timer)
  })
})

function selectUser(user: SimpleUser) {
  selectedUsers.value = [...selectedUsers.value, user]
  searchQuery.value = ''
}

function changeTab(event: KeyboardEvent) {
  switch (event.key) {
    case 'ArrowLeft':
    case 'ArrowRight':
      targetType.value = targetType.value === 'specific_users' ? 'all_active_users' : 'specific_users'
      break
    case 'Home':
      targetType.value = 'specific_users'
      break
    case 'End':
      targetType.value = 'all_active_users'
      break
    default:
      return
  }
  event.preventDefault()
  document.getElementById(`${id}-tab-${targetType.value}`)?.focus()
}

function close() {
  if (!pending.value) emit('close')
}

async function runPreview() {
  if (!props.template || !canPreview.value) return
  const revision = dialogRevision
  const input = payload.value
  pending.value = 'preview'
  requestError.value = ''
  preview.value = null
  try {
    const { data } = await adminCouponsAPI.previewIssue(props.template.id, input)
    if (revision === dialogRevision && input === payload.value) preview.value = data
  } catch (error) {
    if (revision === dialogRevision) {
      requestError.value = couponErrorMessage(error, t, t('admin.coupons.issue.previewError'))
    }
  } finally {
    if (revision === dialogRevision) pending.value = null
  }
}

function askToIssue() {
  if (!canIssue.value) return
  if (targetType.value === 'all_active_users') {
    confirmAll.value = true
    return
  }
  void submitIssue()
}

async function submitIssue() {
  if (targetType.value === 'all_active_users' && !confirmAll.value) return
  confirmAll.value = false
  if (!props.template || !canIssue.value) return
  const revision = dialogRevision
  pending.value = 'issue'
  requestError.value = ''
  preview.value = null
  try {
    const { data } = await adminCouponsAPI.issue(props.template.id, payload.value)
    if (revision !== dialogRevision) return
    appStore.showSuccess(t('admin.coupons.issue.success', { issued: data.issued_count, skipped: data.skipped_count }))
    emit('issued', data)
    emit('close')
  } catch (error) {
    if (revision === dialogRevision) {
      requestError.value = couponErrorMessage(error, t, t('admin.coupons.issue.submitError'))
    }
  } finally {
    if (revision === dialogRevision) pending.value = null
  }
}
</script>
