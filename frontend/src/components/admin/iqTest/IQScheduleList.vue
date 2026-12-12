<template>
  <div class="space-y-3">
    <div class="flex flex-wrap items-center gap-3">
      <button type="button" class="btn btn-primary" :disabled="loading || !groups.length" @click="editor = {}">
        {{ t('admin.iqTests.newSchedule') }}
      </button>
      <label class="flex items-center gap-2 text-sm">
        <span>{{ t('admin.iqTests.groupId') }}</span>
        <select v-model="groupId" class="input min-w-32" :disabled="!groups.length">
          <option :value="undefined">{{ t('common.all') }}</option>
          <option v-if="groupId !== undefined && missingGroup" :value="groupId">{{ groupLabel(groupId) }}</option>
          <option v-for="group in groups" :key="group.id" :value="group.id">{{ group.name }}</option>
        </select>
      </label>
    </div>
    <div v-if="started" class="space-y-1 rounded-lg bg-primary-50 p-3 text-sm text-primary-800 dark:bg-primary-950/40 dark:text-primary-200" role="status">
      <p>{{ t(started.status === 'running' ? 'admin.iqTests.scheduleStarted' : 'admin.iqTests.scheduleFinished', {
        id: started.id, status: t('admin.iqTests.statuses.' + started.status)
      }) }}</p>
      <button type="button" class="font-medium underline" @click="emit('history', started.schedule_id)">{{ t('admin.iqTests.viewRecords') }}</button>
    </div>
    <p v-if="error" class="break-words text-sm text-red-700 dark:text-red-400" role="alert">{{ error }}</p>
    <p v-if="loading" class="text-sm text-gray-500 dark:text-gray-400" role="status">{{ t('common.loading') }}</p>
    <p v-else-if="!error && !schedules.length" class="py-6 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.iqTests.noSchedules') }}</p>
    <div v-if="!loading && schedules.length" class="overflow-x-auto rounded-lg border border-gray-200 dark:border-dark-700">
      <table class="w-full min-w-[68rem] text-left text-sm">
        <thead class="bg-gray-50 text-xs text-gray-600 dark:bg-dark-800 dark:text-gray-300">
          <tr>
            <th v-for="column in columns" :key="column" scope="col" class="px-3 py-2">{{ t('admin.iqTests.' + column) }}</th>
            <th scope="col" class="px-3 py-2">{{ t('common.actions') }}</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
          <tr v-for="schedule in schedules" :key="schedule.id">
            <th scope="row" class="max-w-48 break-words px-3 py-2 font-medium">
              {{ schedule.name }}
              <span class="block text-xs text-gray-600 dark:text-gray-400">{{ t('admin.iqTests.policyModes.' + (schedule.quarantine?.mode || 'off')) }}</span>
              <span v-if="schedule.quarantine?.mode === 'auto'" class="block text-xs">
                {{ t(schedule.quarantine.allow_shared ? 'admin.iqTests.accountScope' : 'admin.iqTests.groupScope') }}
              </span>
              <span v-if="schedule.active_quarantines" class="block text-xs text-amber-700 dark:text-amber-300">{{ t('admin.iqTests.impact', { count: schedule.active_quarantines }) }}</span>
            </th>
            <td class="max-w-40 break-words px-3 py-2">{{ groupLabel(schedule.group_id) }}</td>
            <td class="max-w-40 break-all px-3 py-2">{{ schedule.model_id }}</td>
            <td class="max-w-40 break-words px-3 py-2">{{ prompts.find(prompt => prompt.id === schedule.prompt_id)?.name ?? '#' + schedule.prompt_id }}</td>
            <td class="max-w-32 break-words px-3 py-2 font-mono text-xs">{{ schedule.cron_expression }}</td>
            <td class="whitespace-nowrap px-3 py-2">
              <label class="flex items-center gap-2">
                <input type="checkbox" role="switch" :checked="schedule.enabled" :disabled="busy !== undefined"
                  :aria-label="schedule.name + ' · ' + t('admin.iqTests.enabled')" @change="toggle(schedule, $event)" />
                {{ t(schedule.enabled ? 'admin.iqTests.enabled' : 'admin.iqTests.inactive') }}
              </label>
            </td>
            <td class="whitespace-nowrap px-3 py-2">
              <span v-if="schedule.publish_to_public" class="text-primary-700 dark:text-primary-300">{{ t('admin.iqTests.publicRun') }}</span>
              <span v-else>–</span>
            </td>
            <td class="px-3 py-2 tabular-nums">{{ schedule.max_results }}</td>
            <td class="whitespace-nowrap px-3 py-2">
              <span v-if="schedule.last_status" class="block">{{ t('admin.iqTests.statuses.' + schedule.last_status) }}</span>
              <span class="text-xs tabular-nums">{{ dateLabel(schedule.last_run_at) }}</span>
            </td>
            <td class="whitespace-nowrap px-3 py-2 text-xs tabular-nums">{{ dateLabel(schedule.next_run_at) }}</td>
            <td class="px-3 py-2">
              <div class="flex flex-wrap gap-2">
                <button type="button" class="btn btn-secondary btn-sm" :disabled="busy !== undefined || activeRuns.has(schedule.id)" @click="run(schedule.id)">
                  {{ t(running === schedule.id || activeRuns.has(schedule.id) ? 'admin.iqTests.statuses.running' : 'admin.iqTests.runNow') }}
                </button>
                <button type="button" class="btn btn-secondary btn-sm" @click="emit('history', schedule.id)">{{ t('admin.iqTests.viewHistory') }}</button>
                <button type="button" class="btn btn-secondary btn-sm" :disabled="busy !== undefined" @click="editor = { source: schedule }">{{ t('common.edit') }}</button>
                <button type="button" class="btn btn-secondary btn-sm text-red-700 dark:text-red-400" :disabled="busy !== undefined" @click="pendingDelete = schedule.id">{{ t('common.delete') }}</button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <IQScheduleEditor v-if="editor" :source="editor.source" :groups="groups" :prompts="prompts"
      :group-id="missingGroup ? undefined : groupId" @close="editor = undefined" @saved="saved" />
    <ConfirmDialog :show="pendingDelete !== undefined" :title="t('common.delete')"
      :message="deleteMessage" danger @cancel="pendingDelete = undefined" @confirm="remove" />
  </div>
</template>

<script setup lang="ts">
import { useIntervalFn } from '@vueuse/core'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { iqTestsAPI, type IQPrompt, type IQRun, type IQSchedule, type IQScheduleInput } from '@/api/admin/iqTests'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import { useAppStore } from '@/stores/app'
import type { AdminGroup } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'
import IQScheduleEditor from './IQScheduleEditor.vue'

const props = defineProps<{ prompts: IQPrompt[]; initialGroupId?: number }>()
const emit = defineEmits<{ history: [scheduleId: number] }>()
const { t, locale } = useI18n()
const app = useAppStore()
const columns = ['scheduleName', 'groupId', 'model', 'prompt', 'cronExpression', 'enabled', 'autoPublish', 'maxResults', 'lastRun', 'nextRun']
const groups = ref<AdminGroup[]>([])
const schedules = ref<IQSchedule[]>([])
const groupId = ref(props.initialGroupId)
const missingGroup = computed(() => groupId.value !== undefined && !groups.value.some(group => group.id === groupId.value))
const loading = ref(false)
const groupsError = ref('')
const actionError = ref('')
const error = computed(() => actionError.value || groupsError.value)
const editor = ref<{ source?: IQSchedule }>()
const pendingDelete = ref<number>()
const deleteMessage = computed(() => {
  const count = schedules.value.find(item => item.id === pendingDelete.value)?.active_quarantines
  return t('admin.iqTests.confirmDeleteSchedule') + (count ? ' ' + t('admin.iqTests.impact', { count }) : '')
})
const busy = ref<number>()
const running = ref<number>()
const started = ref<IQRun & { schedule_id: number }>()
const activeRuns = ref(new Map<number, number>())
const pollController = new AbortController()
let polling = false
const { pause: stopPolling, resume: startPolling } = useIntervalFn(pollScheduleRuns, 4000, { immediate: false })
let loadVersion = 0

watch(() => props.initialGroupId, id => { groupId.value = id })
watch(groupId, () => { void load() }, { immediate: true })
onMounted(async () => {
  try {
    groups.value = await adminAPI.groups.getAllIncludingInactive()
  } catch (err) {
    groupsError.value = message(err, 'admin.iqTests.loadError')
  }
})
onBeforeUnmount(() => {
  stopPolling()
  pollController.abort()
})

async function pollScheduleRuns() {
  if (polling) return
  polling = true
  try {
    const visited = await Promise.allSettled(Array.from(activeRuns.value, async ([scheduleId, runId]) => {
      const run = await iqTestsAPI.getRun(runId, pollController.signal).catch((err: unknown) => {
        if (err && typeof err === 'object' && 'status' in err && err.status === 404) return undefined
        throw err
      })
      if (pollController.signal.aborted || run?.status === 'running') return false
      if (started.value?.id === runId) {
        started.value = run ? { ...run, schedule_id: scheduleId } : undefined
      }
      activeRuns.value.delete(scheduleId)
      return true
    }))
    if (pollController.signal.aborted) return
    if (!activeRuns.value.size) stopPolling()
    if (visited.some(entry => entry.status === 'fulfilled' && entry.value)) await load()
  } finally {
    polling = false
  }
}

function message(err: unknown, fallback: string) {
  return err && typeof err === 'object' && 'status' in err && err.status === 403
    ? t('admin.iqTests.forbidden')
    : extractApiErrorMessage(err, t(fallback))
}

function groupLabel(id: number) {
  return groups.value.find(group => group.id === id)?.name ?? t('admin.iqTests.groupTarget', { id })
}

function dateLabel(value?: string | null) {
  return value ? new Date(value).toLocaleString(locale.value) : '–'
}

async function load() {
  const version = ++loadVersion
  loading.value = true
  actionError.value = ''
  try {
    const rows = await iqTestsAPI.listSchedules(groupId.value === undefined ? undefined : { group_id: groupId.value })
    if (version === loadVersion) schedules.value = rows
  } catch (err) {
    if (version === loadVersion) {
      schedules.value = []
      actionError.value = message(err, 'admin.iqTests.loadError')
    }
  } finally {
    if (version === loadVersion) loading.value = false
  }
}

async function saved() {
  editor.value = undefined
  app.showSuccess(t('admin.iqTests.saved'))
  await load()
}

async function toggle(schedule: IQSchedule, event: Event) {
  const input = event.currentTarget as HTMLInputElement
  const enabled = input.checked
  input.checked = schedule.enabled
  if (busy.value !== undefined) return
  busy.value = schedule.id
  actionError.value = ''
  const { name, group_id, prompt_id, model_id, cron_expression, publish_to_public, max_results } = schedule
  const update: IQScheduleInput = { name, group_id, prompt_id, model_id, cron_expression, publish_to_public, max_results, enabled, quarantine: schedule.quarantine }
  try {
    await iqTestsAPI.saveSchedule(update, schedule.id)
    await load()
  } catch (err) {
    actionError.value = message(err, 'admin.iqTests.saveError')
  } finally {
    busy.value = undefined
  }
}

async function run(id: number) {
  if (busy.value !== undefined || activeRuns.value.has(id)) return
  busy.value = running.value = id
  actionError.value = ''
  try {
    const run = await iqTestsAPI.runSchedule(id)
    if (pollController.signal.aborted) return
    started.value = { ...run, schedule_id: id }
    if (run.status === 'running') {
      const first = activeRuns.value.size === 0
      activeRuns.value.set(id, run.id)
      if (first) startPolling()
    } else {
      void load()
    }
  } catch (err) {
    actionError.value = message(err, 'admin.iqTests.runError')
  } finally {
    busy.value = running.value = undefined
  }
}

async function remove() {
  if (pendingDelete.value === undefined || busy.value !== undefined) return
  const id = pendingDelete.value
  pendingDelete.value = undefined
  busy.value = id
  actionError.value = ''
  try {
    await iqTestsAPI.deleteSchedule(id)
    await load()
  } catch (err) {
    actionError.value = message(err, 'admin.iqTests.deleteError')
  } finally {
    busy.value = undefined
  }
}
</script>
