<template>
  <BaseDialog
    :show="open"
    :title="t('admin.coupons.issue.title')"
    width="extra-wide"
    :show-close-button="!pending"
    :close-on-escape="!pending"
    @close="close"
  >
    <div v-if="template" class="grid gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(14rem,16rem)]">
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
            :class="tab === target
              ? 'bg-white text-primary-700 shadow-sm dark:bg-dark-600 dark:text-primary-300'
              : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-gray-100'"
            :aria-selected="tab === target"
            :aria-controls="`${id}-panel-${target}`"
            :tabindex="tab === target ? 0 : -1"
            @click="tab = target"
            @keydown="changeTab"
          >
            {{ t(target === 'specific_users' ? 'admin.coupons.issue.picker.tab' : 'admin.coupons.issue.targets.all_active_users') }}
          </button>
        </div>

        <div
          :id="`${id}-panel-${tab}`"
          :aria-labelledby="`${id}-tab-${tab}`"
          class="space-y-3"
          role="tabpanel"
        >
          <p
            v-if="tab === 'all_active_users'"
            class="rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-sm text-amber-900 dark:border-amber-800/60 dark:bg-amber-900/20 dark:text-amber-300"
          >
            {{ t('admin.coupons.issue.allHint') }}
          </p>
          <p v-if="bulk" class="text-sm text-gray-600 dark:text-gray-300">
            {{ t('admin.coupons.issue.picker.bulkHint') }}
          </p>
          <CouponCandidatePicker
            v-if="open"
            :key="`candidates-${template.id}`"
            :template-id="template.id"
            :target="targetType"
            :bulk="bulk"
            :selected-count="selectedUsers.size"
            :is-selected="isSelected"
            :is-excluded="isExcluded"
            @filter-changed="selectedFilter = null"
            @select-all="selectedFilter = $event"
            @manual="selectedFilter = null"
            @toggle-page="togglePage"
            @toggle-user="toggleUser"
          />

          <template v-if="!bulk">
            <ul v-if="selectedUsers.size" class="flex max-h-24 flex-wrap gap-1.5 overflow-auto">
              <li v-for="user in selectedUsers.values()" :key="user.id" class="min-w-0">
                <button
                  type="button"
                  class="inline-flex max-w-full items-center gap-1 rounded-md bg-primary-50 px-2 py-1 text-xs text-primary-700 hover:bg-primary-100 dark:bg-primary-900/30 dark:text-primary-300 dark:hover:bg-primary-900/60"
                  :aria-label="t('admin.coupons.issue.removeUser', { email: user.email })"
                  @click="selectedUsers.delete(user.id)"
                >
                  <span class="min-w-0 truncate">{{ user.email }}</span>
                  <Icon name="x" size="xs" class="shrink-0" />
                </button>
              </li>
            </ul>
            <details class="rounded-lg border border-gray-200 dark:border-dark-700">
              <summary class="cursor-pointer px-3 py-2 text-sm font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.coupons.issue.identifiers') }}
                <span v-if="identifiers.length" class="ml-1 tabular-nums">({{ identifiers.length }})</span>
              </summary>
              <textarea
                :id="`${id}-identifiers`"
                v-model="identifiersText"
                rows="2"
                class="input mx-3 mb-3 w-[calc(100%-1.5rem)] resize-y"
                :aria-label="t('admin.coupons.issue.identifiers')"
                :placeholder="t('admin.coupons.issue.identifiersPlaceholder')"
              ></textarea>
            </details>
          </template>
          <CouponIssueExclusions
            v-else
            :key="`exclusions-${template.id}`"
            v-model="exclusionsText"
            :template-id="template.id"
            :users="[...excludedUsers.values()]"
            :identifiers="excludedIdentifiers"
            :is-excluded="isExcluded"
            @add-identifiers="addExclusions"
            @add-user="excludeUser"
            @restore-user="restoreUser"
            @restore-identifier="restoreIdentifier"
          />
        </div>
      </fieldset>

      <aside class="flex min-w-0 flex-col gap-4 lg:sticky lg:top-0 lg:self-start">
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

        <fieldset :disabled="Boolean(pending) || confirmAll" class="min-w-0 space-y-4">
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
      </aside>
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
      <div v-for="warning in previewWarnings" :key="warning.key" class="mt-3 border-t border-gray-200 pt-3 text-sm dark:border-dark-700" role="alert">
        <p class="font-medium text-amber-800 dark:text-amber-300">{{ t(warning.key) }}</p>
        <ul class="mt-1 flex max-h-24 flex-wrap gap-1 overflow-y-auto text-xs text-gray-700 dark:text-gray-300">
          <li
            v-for="identifier in warning.identifiers"
            :key="identifier"
            class="max-w-full break-all rounded border border-gray-200 px-1.5 py-0.5 dark:border-dark-600"
          >
            {{ identifier }}
          </li>
        </ul>
      </div>
      <p v-if="preview.missing_exclude_identifiers?.length" class="mt-3 text-sm text-amber-800 dark:text-amber-300">
        {{ t('admin.coupons.issue.picker.unresolved') }}
      </p>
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
    :message="t('admin.coupons.issue.confirmAllMessage', { count: preview?.issued_count ?? 0, excluded: preview?.excluded_count ?? 0 })"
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
  type CouponIssueCandidate,
  type CouponIssueInput,
  type CouponIssuePreview,
  type CouponIssueResult,
  type CouponIssueTarget,
  type CouponIssueUserFilter,
} from '@/api/admin/coupons'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { formatPaymentAmount } from '@/components/payment/currency'
import { useAppStore } from '@/stores/app'
import { formatDateTimeToMinute } from '@/utils/format'
import CouponCandidatePicker from './CouponCandidatePicker.vue'
import CouponIssueExclusions from './CouponIssueExclusions.vue'
import { couponErrorMessage, formatCouponDiscount } from './couponDisplay'

const props = defineProps<{ open: boolean; template: AdminCouponTemplate | null }>()
const emit = defineEmits<{ close: []; issued: [result: CouponIssueResult] }>()
const { t, locale } = useI18n()
const appStore = useAppStore()
const id = useId()
const targets = ['specific_users', 'all_active_users'] as const
type IssueTab = typeof targets[number]
const examples = ['thanks', 'apology', 'loyalty'] as const
const noteLimit = 200

const tab = ref<IssueTab>('specific_users')
const selectedFilter = ref<CouponIssueUserFilter | null>(null)
const targetType = computed<CouponIssueTarget>(() => tab.value === 'all_active_users'
  ? 'all_active_users'
  : selectedFilter.value ? 'filtered_users' : 'specific_users')
const bulk = computed(() => targetType.value !== 'specific_users')
const selectedUsers = ref(new Map<number, CouponIssueCandidate>())
const excludedUsers = ref(new Map<number, CouponIssueCandidate>())
const excludedIdentifiers = ref<string[]>([])
const exclusionsText = ref('')
const identifiersText = ref('')
const grantNote = ref('')
const remark = ref('')
const preview = ref<CouponIssuePreview | null>(null)
const requestError = ref('')
const pending = ref<'preview' | 'issue' | null>(null)
const confirmAll = ref(false)
let dialogRevision = 0

function splitIdentifiers(text: string) {
  return [...new Set(text.split(/[,，\r\n]+/).map(value => value.trim()).filter(Boolean))]
}

const identifiers = computed(() => splitIdentifiers(identifiersText.value))
const noteLength = computed(() => Array.from(grantNote.value).length)
const payload = computed<CouponIssueInput>(() => {
  const data: CouponIssueInput = {
    target_type: targetType.value,
    grant_note: grantNote.value.trim(),
    remark: remark.value.trim(),
  }
  if (bulk.value) {
    if (targetType.value === 'filtered_users' && selectedFilter.value) data.filter = selectedFilter.value
    if (excludedUsers.value.size) data.exclude_user_ids = [...excludedUsers.value.keys()]
    if (excludedIdentifiers.value.length) data.exclude_identifiers = excludedIdentifiers.value
  } else {
    data.user_ids = [...selectedUsers.value.keys()]
    data.identifiers = identifiers.value
  }
  return data
})

const canPreview = computed(() => props.open && props.template?.status === 'active' && !pending.value &&
  !confirmAll.value && noteLength.value <= noteLimit &&
  (bulk.value ? !exclusionsText.value.trim() : selectedUsers.value.size > 0 || identifiers.value.length > 0))
const canIssue = computed(() => canPreview.value && (preview.value?.issued_count ?? 0) > 0 &&
  !preview.value?.missing_exclude_identifiers?.length)
const previewStats = computed(() => preview.value ? [
  { key: 'requested', value: preview.value.requested_count },
  { key: bulk.value ? 'excluded' : 'inactive', value: bulk.value ? preview.value.excluded_count ?? 0 : preview.value.inactive_count },
  { key: 'limit', value: preview.value.max_per_user_count },
  { key: 'eligible', value: preview.value.issued_count },
] : [])
const previewWarnings = computed(() => [
  { key: 'admin.coupons.issue.missing', identifiers: preview.value?.missing_identifiers },
  { key: 'admin.coupons.issue.picker.missingExclusions', identifiers: preview.value?.missing_exclude_identifiers },
].filter(warning => warning.identifiers?.length))
const validityDates = computed(() => [
  formatDateTimeToMinute(props.template?.valid_from, locale.value),
  formatDateTimeToMinute(props.template?.valid_until, locale.value),
].filter(Boolean).join(' – '))

watch([() => props.open, () => props.template?.id], () => {
  dialogRevision += 1
  tab.value = 'specific_users'
  selectedFilter.value = null
  selectedUsers.value = new Map()
  excludedUsers.value = new Map()
  excludedIdentifiers.value = []
  exclusionsText.value = ''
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

function identifierMatches(identifier: string, user: CouponIssueCandidate) {
  const value = identifier.toLowerCase()
  return value === user.email.toLowerCase() ||
    (/^\+?\d+$/.test(value) && value.replace(/^\+?0*/, '') === String(user.id))
}

function isSelected(user: CouponIssueCandidate) {
  return selectedUsers.value.has(user.id)
}

function isExcluded(user: CouponIssueCandidate) {
  return excludedUsers.value.has(user.id) || excludedIdentifiers.value.some(value => identifierMatches(value, user))
}

function togglePage(users: CouponIssueCandidate[], selected: boolean) {
  for (const user of users) {
    if (selected) selectedUsers.value.set(user.id, user)
    else selectedUsers.value.delete(user.id)
  }
}

function toggleUser(user: CouponIssueCandidate, selected: boolean) {
  if (!bulk.value) {
    togglePage([user], selected)
  } else if (selected) {
    restoreUser(user)
  } else {
    excludeUser(user)
  }
}

function excludeUser(user: CouponIssueCandidate) {
  excludedUsers.value.set(user.id, user)
  excludedIdentifiers.value = excludedIdentifiers.value.filter(value => !identifierMatches(value, user))
}

function restoreUser(user: CouponIssueCandidate) {
  excludedUsers.value.delete(user.id)
  excludedIdentifiers.value = excludedIdentifiers.value.filter(value => !identifierMatches(value, user))
}

function restoreIdentifier(identifier: string) {
  excludedIdentifiers.value = excludedIdentifiers.value.filter(value => value !== identifier)
}

function addExclusions() {
  const users = [...excludedUsers.value.values()]
  const added = splitIdentifiers(exclusionsText.value).filter(value => !users.some(user => identifierMatches(value, user)))
  excludedIdentifiers.value = [...new Set([...excludedIdentifiers.value, ...added])]
  exclusionsText.value = ''
}

function changeTab(event: KeyboardEvent) {
  switch (event.key) {
    case 'ArrowLeft':
    case 'ArrowRight':
      tab.value = tab.value === 'specific_users' ? 'all_active_users' : 'specific_users'
      break
    case 'Home':
      tab.value = 'specific_users'
      break
    case 'End':
      tab.value = 'all_active_users'
      break
    default:
      return
  }
  event.preventDefault()
  document.getElementById(`${id}-tab-${tab.value}`)?.focus()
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
  if (bulk.value) {
    confirmAll.value = true
    return
  }
  void submitIssue()
}

async function submitIssue() {
  if (bulk.value && !confirmAll.value) return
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
