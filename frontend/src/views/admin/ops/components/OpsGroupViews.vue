<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { OpsGroupView } from '@/api/admin/ops'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { platformDisplayName } from '@/constants/platformCatalog'
import OpsGroupPicker from './OpsGroupPicker.vue'

const props = defineProps<{
  platform: string
  platformOptions: { value: string; label: string }[]
  groups: { id: number; name: string; platform: string }[]
  groupIds: number[]
  views: OpsGroupView[]
  defaultViewId: string
  saving: boolean
  ready: boolean
  maxGroups: number
  groupsLoading: boolean
  groupsLoadFailed: boolean
}>()

type ViewConfiguration = { group_views: OpsGroupView[]; default_group_view_id: string }
const emit = defineEmits<{
  apply: [view: OpsGroupView | null]
  save: [configuration: ViewConfiguration, done: (saved: boolean) => void]
  retryGroups: []
}>()
const { t } = useI18n()
const maxViews = 30
const maxNameLength = 80

const showDialog = ref(false)
const draftViews = ref<OpsGroupView[]>([])
const draftDefaultId = ref('')
const editor = ref<OpsGroupView>()
const submitting = ref(false)

function sameScope(view: OpsGroupView) {
  if ((view.platform || '') !== props.platform || view.group_ids.length !== props.groupIds.length) return false
  const ids = new Set(props.groupIds)
  return view.group_ids.every((id) => ids.has(id))
}

const editorGroups = computed(() => {
  const platform = editor.value?.platform
  return platform ? props.groups.filter((group) => group.platform === platform) : props.groups
})
const canKeepEditor = computed(() => {
  const name = editor.value?.name.trim() ?? ''
  return name.length > 0 && Array.from(name).length <= maxNameLength
})
const canSave = computed(() => !props.saving && !submitting.value && (
  editor.value ? canKeepEditor.value :
    draftDefaultId.value !== props.defaultViewId || JSON.stringify(draftViews.value) !== JSON.stringify(props.views)
))

function openDialog(withCurrent = false) {
  draftViews.value = props.views.map((view) => ({ ...view, group_ids: [...view.group_ids] }))
  draftDefaultId.value = props.defaultViewId
  editor.value = undefined
  showDialog.value = true
  if (withCurrent) startView()
}

function closeDialog() {
  if (!props.saving && !submitting.value) showDialog.value = false
}

function startView(view?: OpsGroupView) {
  if (view) {
    editor.value = { ...view, group_ids: [...view.group_ids] }
  } else if (draftViews.value.length < maxViews) {
    editor.value = {
      id: globalThis.crypto?.randomUUID?.() ?? `view-${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`,
      name: '',
      platform: props.platform || undefined,
      group_ids: [...props.groupIds]
    }
  }
}

function setEditorPlatform(platform: string) {
  if (!editor.value) return
  editor.value.platform = platform || undefined
  if (!platform) return
  const incompatible = new Set(props.groups.filter((group) => group.platform !== platform).map((group) => group.id))
  editor.value.group_ids = editor.value.group_ids.filter((id) => !incompatible.has(id))
}

function keepEditor() {
  if (!editor.value || !canKeepEditor.value) return
  const view = { ...editor.value, name: editor.value.name.trim() }
  const index = draftViews.value.findIndex((item) => item.id === view.id)
  if (index < 0) draftViews.value.push(view)
  else draftViews.value.splice(index, 1, view)
  editor.value = undefined
}

function removeView(id: string) {
  draftViews.value = draftViews.value.filter((view) => view.id !== id)
  if (draftDefaultId.value === id) draftDefaultId.value = ''
}

function save() {
  if (!canSave.value) return
  if (editor.value) keepEditor()
  submitting.value = true
  emit('save', { group_views: draftViews.value, default_group_view_id: draftDefaultId.value }, (saved) => {
    submitting.value = false
    if (saved) showDialog.value = false
  })
}
</script>

<template>
  <nav class="flex min-w-0 flex-wrap items-center gap-2" :aria-label="t('admin.ops.groupViews.title')">
    <button
      type="button"
      class="view-pill"
      :class="{ 'view-pill-active': !platform && !groupIds.length }"
      :aria-pressed="!platform && !groupIds.length"
      @click="emit('apply', null)"
    >
      {{ t('common.all') }}
    </button>
    <button
      v-for="view in views"
      :key="view.id"
      type="button"
      class="view-pill min-w-0 gap-1.5"
      :class="{ 'view-pill-active': sameScope(view) }"
      :aria-pressed="sameScope(view)"
      :title="view.name"
      @click="emit('apply', view)"
    >
      <span class="max-w-[13rem] truncate">{{ view.name }}</span>
      <span v-if="view.id === defaultViewId" class="rounded-full bg-gray-100 px-1.5 py-0.5 text-[10px] dark:bg-dark-700">
        {{ t('admin.ops.groupViews.default') }}
      </span>
    </button>
    <button type="button" class="view-pill border-dashed" :disabled="!ready || saving" @click="openDialog()">
      <Icon name="plus" size="sm" />
      {{ t('admin.ops.groupViews.manage') }}
    </button>
    <button
      v-if="platform || groupIds.length"
      type="button"
      class="view-pill border-dashed"
      :disabled="!ready || saving || views.length >= maxViews"
      @click="openDialog(true)"
    >
      {{ t('admin.ops.groupViews.saveCurrent') }}
    </button>
  </nav>

  <BaseDialog :show="showDialog" :title="t('admin.ops.groupViews.manage')" width="wide" @close="closeDialog">
    <div class="space-y-4" :aria-busy="saving">
      <form v-if="editor" class="space-y-3" @submit.prevent="keepEditor">
        <div class="grid gap-3 sm:grid-cols-2">
          <label class="block">
            <span class="input-label">{{ t('common.name') }}</span>
            <input v-model="editor.name" type="text" class="input" required />
          </label>
          <label class="block">
            <span class="input-label">{{ t('admin.ops.systemLogs.platform') }}</span>
            <select class="input" :value="editor.platform || ''" @change="setEditorPlatform(($event.target as HTMLSelectElement).value)">
              <option v-for="option in platformOptions" :key="option.value" :value="option.value">{{ option.label }}</option>
            </select>
          </label>
        </div>
        <p v-if="Array.from(editor.name.trim()).length > maxNameLength" role="alert" class="text-sm text-red-600 dark:text-red-400">
          {{ t('admin.ops.groupViews.nameLimit', { count: maxNameLength }) }}
        </p>
        <OpsGroupPicker
          v-model="editor.group_ids"
          inline
          :groups="editorGroups"
          :max-groups="maxGroups"
          :loading="groupsLoading"
          :load-failed="groupsLoadFailed"
          @retry="emit('retryGroups')"
        />
        <div class="flex justify-end gap-2">
          <button class="btn btn-sm btn-secondary" type="button" @click="editor = undefined">{{ t('common.cancel') }}</button>
          <button class="btn btn-sm btn-primary" type="submit" :disabled="!canKeepEditor">{{ t('common.apply') }}</button>
        </div>
      </form>
      <template v-else>
        <ul v-if="draftViews.length" class="divide-y divide-gray-100 dark:divide-dark-700">
          <li v-for="view in draftViews" :key="view.id" class="flex flex-wrap items-center justify-between gap-2 py-2.5 first:pt-0">
            <div class="min-w-0">
              <p class="break-words text-sm font-semibold text-gray-900 dark:text-gray-100">{{ view.name }}</p>
              <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
                <span v-if="view.platform">{{ platformDisplayName(view.platform) }} · </span>
                {{ view.group_ids.length ? t('admin.ops.groupViews.selectedGroups', { count: view.group_ids.length }) : t('admin.ops.groupViews.allGroups') }}
              </p>
            </div>
            <div class="flex flex-wrap items-center gap-1.5">
              <button type="button" class="btn btn-sm btn-secondary" :disabled="saving" @click="draftDefaultId = draftDefaultId === view.id ? '' : view.id">
                {{ t(draftDefaultId === view.id ? 'admin.ops.groupViews.unsetDefault' : 'admin.ops.groupViews.setDefault') }}
              </button>
              <button type="button" class="btn btn-sm btn-secondary" :disabled="saving" @click="startView(view)">{{ t('common.edit') }}</button>
              <button type="button" class="btn btn-sm btn-danger" :disabled="saving" @click="removeView(view.id)">{{ t('common.delete') }}</button>
            </div>
          </li>
        </ul>
        <p v-else class="text-sm text-gray-500 dark:text-gray-400">{{ t('admin.ops.groupViews.empty') }}</p>
        <button type="button" class="btn btn-sm btn-secondary gap-1" :disabled="saving || draftViews.length >= maxViews" @click="startView()">
          <Icon name="plus" size="sm" />
          {{ t('admin.ops.groupViews.create') }}
        </button>
        <p v-if="draftViews.length >= maxViews" class="text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.ops.groupViews.viewLimit', { count: maxViews }) }}
        </p>
      </template>
    </div>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="saving" @click="closeDialog">{{ t('common.cancel') }}</button>
      <button type="button" class="btn btn-primary" :disabled="!canSave" @click="save">
        {{ t(saving ? 'common.saving' : 'common.save') }}
      </button>
    </template>
  </BaseDialog>
</template>

<style scoped>
.view-pill {
  @apply inline-flex max-w-full items-center rounded-full border border-gray-200 px-3 py-1 text-xs font-medium text-gray-700 transition-colors;
  @apply hover:bg-gray-50 focus-visible:outline focus-visible:outline-2 focus-visible:outline-primary-500 disabled:cursor-not-allowed disabled:opacity-50;
  @apply dark:border-dark-600 dark:text-gray-300 dark:hover:bg-dark-700;
}

.view-pill-active {
  @apply border-primary-300 bg-primary-50 text-primary-700 hover:bg-primary-100;
  @apply dark:border-primary-600 dark:bg-primary-900/30 dark:text-primary-300 dark:hover:bg-primary-900/40;
}
</style>
