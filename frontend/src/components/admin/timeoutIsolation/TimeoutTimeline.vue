<template>
  <BaseDialog show width="wide" :title="label('timeline') + ' #' + id" @close="emit('close')">
    <p v-if="loading" role="status">{{ t('common.loading') }}</p>
    <div v-else-if="error" role="alert" class="flex items-center gap-3 text-red-700 dark:text-red-400">
      {{ error }}
      <button type="button" class="btn btn-secondary" @click="load">{{ t('common.refresh') }}</button>
    </div>
    <div v-else-if="detail" class="space-y-4 break-words text-sm">
      <header class="flex flex-wrap items-center gap-2">
        <h4 class="font-semibold">{{ detail.group_name }} #{{ detail.group_id }} · {{ detail.account_name }} #{{ detail.account_id }}</h4>
        <span class="badge badge-gray">{{ label('status.' + detail.status) }}</span>
        <span class="badge" :class="detail.schedulable ? 'badge-success' : 'badge-warning'">
          {{ label(detail.schedulable ? 'available' : 'unavailable') }}
        </span>
        <span v-if="detail.blockers?.length">{{ detail.blockers.map(reason).join(' · ') }}</span>
      </header>
      <p v-if="!events.length">{{ label('noEvents') }}</p>
      <ol v-else class="ml-1.5 border-l border-gray-200 pl-5 dark:border-dark-600">
        <li v-for="(event, index) in events" :key="index" class="relative space-y-1 pb-5 last:pb-0">
          <span class="absolute -left-[1.625rem] top-1.5 h-2.5 w-2.5 rounded-full"
            :class="dot(event.kind)" aria-hidden="true"></span>
          <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
            <strong>{{ label('events.' + event.title) }}</strong>
            <time :datetime="event.at" class="text-xs tabular-nums text-gray-600 dark:text-gray-400">{{ formatDateTime(event.at) }}</time>
            <span v-if="event.elapsed_ms > 0" class="font-mono text-xs">{{ event.elapsed_ms }} ms</span>
          </div>
          <div class="flex flex-wrap gap-x-3 gap-y-1">
            <span v-if="event.account_id">{{ label('account') }} #{{ event.account_id }}
              <span v-if="event.next_account_id"> → #{{ event.next_account_id }}</span>
            </span>
            <span v-if="event.model || event.effort">{{ event.model }} {{ event.effort }}</span>
            <span v-if="event.phase">{{ reason(event.phase) }}</span>
            <span v-if="event.reason">{{ reason(event.reason) }}</span>
          </div>
          <p v-if="event.request_id || event.attempt_id" class="break-all text-xs text-gray-600 dark:text-gray-400">
            <span v-if="event.request_id">{{ label('request') }} {{ event.request_id }}</span>
            <span v-if="event.attempt_id"> · {{ label('attempt') }} #{{ event.attempt_id }}</span>
          </p>
          <p v-if="event.kind === 'probe_pass' || event.kind === 'probe_fail'" class="text-xs text-gray-600 dark:text-gray-400">
            {{ event.usage }} · {{ label('probeCost') }} {{ cost(event.cost) }}
          </p>
        </li>
      </ol>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { timeoutIsolationAPI, type TimeoutCase, type TimeoutEvent } from '@/api/admin/timeoutIsolation'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { formatDateTime } from '@/utils/format'
import { useTimeoutLabels } from './useTimeoutLabels'

const props = defineProps<{ id: number }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const { label, reason, message, cost, probeInfo } = useTimeoutLabels()
const detail = ref<TimeoutCase>()
const loading = ref(false)
const error = ref('')
const events = computed(() => (detail.value?.events ?? []).map(event => ({
  ...event,
  ...probeInfo(event.reason),
  title: event.kind === 'blocked' && ['total_budget', 'no_candidates'].includes(event.reason) ? 'blockedRequest' : event.kind
})))

function dot(kind: TimeoutEvent['kind']) {
  if (['timeout', 'probe_fail', 'blocked', 'isolated', 'manual'].includes(kind)) return 'bg-amber-500'
  if (['success', 'saved', 'probe_pass', 'released'].includes(kind)) return 'bg-emerald-500'
  return 'bg-primary-500'
}

async function load() {
  if (loading.value) return
  loading.value = true
  error.value = ''
  try {
    detail.value = await timeoutIsolationAPI.get(props.id)
  } catch (err) {
    error.value = message(err)
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>
