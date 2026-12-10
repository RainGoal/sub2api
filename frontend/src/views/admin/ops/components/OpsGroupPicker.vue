<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { platformDisplayName } from '@/constants/platformCatalog'

const props = defineProps<{
  modelValue: number[]
  groups: { id: number; name: string; platform: string }[]
  maxGroups: number
  disabled?: boolean
  loading?: boolean
  loadFailed?: boolean
  inline?: boolean
}>()

const emit = defineEmits<{
  'update:modelValue': [groupIds: number[]]
  retry: []
}>()

const { t } = useI18n()
const panelId = useId()
const container = ref<HTMLElement>()
const trigger = ref<HTMLButtonElement>()
const searchInput = ref<HTMLInputElement>()
const open = ref(false)
const query = ref('')
const dropUp = ref(false)
const alignRight = ref(false)

const selected = computed(() => new Set(props.modelValue))
const selectionLabel = computed(() => {
  if (selected.value.size === 0) return t('admin.ops.groupViews.allGroups')
  if (selected.value.size === 1) {
    const id = props.modelValue[0]
    return props.groups.find((group) => group.id === id)?.name ?? `#${id}`
  }
  return t('admin.ops.groupViews.selectedGroups', { count: selected.value.size })
})
const visibleGroups = computed(() => {
  const search = query.value.trim().toLowerCase()
  return props.groups.filter((group) => group.name.toLowerCase().includes(search))
})
const selectAllIds = computed(() => [...new Set([...props.modelValue, ...visibleGroups.value.map((group) => group.id)])])
const canSelectAll = computed(() =>
  selectAllIds.value.length > selected.value.size && selectAllIds.value.length <= props.maxGroups
)
const reachedLimit = computed(() => selectAllIds.value.length > props.maxGroups)

function setSelected(ids: number[]) {
  emit('update:modelValue', [...new Set(ids)].sort((a, b) => a - b))
}

function toggle(groupId: number) {
  if (selected.value.has(groupId)) {
    setSelected(props.modelValue.filter((id) => id !== groupId))
  } else if (selected.value.size < props.maxGroups) {
    setSelected([...props.modelValue, groupId])
  }
}

function close() {
  open.value = false
  query.value = ''
}

function toggleOpen() {
  if (open.value) {
    close()
    return
  }
  const rect = trigger.value?.getBoundingClientRect()
  if (rect) {
    dropUp.value = window.innerHeight - rect.bottom < 320 && rect.top > window.innerHeight - rect.bottom
    alignRight.value = window.innerWidth - rect.left < 300 && rect.right >= 300
  }
  open.value = true
  void nextTick(() => searchInput.value?.focus())
}

function onOutsidePointer(event: PointerEvent) {
  if (open.value && event.target instanceof Node && !container.value?.contains(event.target)) close()
}

function onEscape(event: KeyboardEvent) {
  if (!open.value) return
  event.stopPropagation()
  close()
  trigger.value?.focus()
}

onMounted(() => document.addEventListener('pointerdown', onOutsidePointer))
onUnmounted(() => document.removeEventListener('pointerdown', onOutsidePointer))
</script>

<template>
  <div ref="container" class="relative min-w-0" @keydown.esc="onEscape">
    <button
      ref="trigger"
      type="button"
      class="input flex items-center justify-between gap-2 text-left hover:border-gray-300 disabled:cursor-not-allowed disabled:opacity-60 dark:hover:border-dark-500"
      v-if="!inline"
      :class="open ? 'border-primary-500 ring-2 ring-primary-500/30' : ''"
      :aria-expanded="open"
      :aria-controls="panelId"
      :aria-label="`${t('admin.ops.groupViews.groups')} · ${selectionLabel}`"
      :disabled="disabled"
      @click="toggleOpen"
    >
      <span class="truncate">{{ selectionLabel }}</span>
      <Icon name="chevronDown" size="sm" class="shrink-0 text-gray-400" :class="{ 'rotate-180': open }" />
    </button>

    <div
      v-if="inline || open"
      :id="panelId"
      role="group"
      :aria-label="t('admin.ops.groupViews.groups')"
      class="rounded-xl border border-gray-200 bg-white p-2 dark:border-dark-600 dark:bg-dark-800"
      :class="inline ? '' : ['absolute z-30 w-72 max-w-[calc(100vw-3rem)] shadow-lg', dropUp ? 'bottom-full mb-1' : 'top-full mt-1', alignRight ? 'right-0' : 'left-0']"
    >
      <input
        ref="searchInput"
        v-model="query"
        type="search"
        class="input !px-2 !py-1.5"
        :aria-label="t('admin.ops.groupViews.searchGroups')"
        :placeholder="t('admin.ops.groupViews.searchGroups')"
      />
      <div class="flex items-center justify-between gap-2 py-1">
        <button type="button" class="btn btn-sm btn-secondary" :disabled="disabled || !canSelectAll" @click="setSelected(selectAllIds)">
          {{ query.trim() ? t('admin.ops.groupViews.selectMatches') : t('common.selectAll') }}
        </button>
        <button type="button" class="btn btn-sm btn-secondary" :disabled="disabled || !selected.size" @click="setSelected([])">
          {{ t('common.clear') }}
        </button>
      </div>
      <p v-if="reachedLimit" class="px-1 pb-1 text-xs text-gray-500 dark:text-gray-400">
        {{ t('admin.ops.groupViews.groupLimit', { count: maxGroups }) }}
      </p>
      <p v-if="loading" role="status" class="px-2 py-2 text-sm text-gray-500 dark:text-gray-400">
        {{ t('common.loading') }}
      </p>
      <div v-else-if="loadFailed" role="status" class="px-2 py-2 text-sm text-gray-500 dark:text-gray-400">
        <p>{{ t('admin.ops.groupViews.groupsLoadFailed') }}</p>
        <button type="button" class="btn btn-sm btn-secondary mt-2" @click="emit('retry')">{{ t('common.refresh') }}</button>
      </div>
      <p v-else-if="!visibleGroups.length" class="px-2 py-2 text-sm text-gray-500 dark:text-gray-400">
        {{ t(query.trim() ? 'common.noOptionsFound' : 'common.noGroupsAvailable') }}
      </p>
      <div v-else class="max-h-[min(33vh,15rem)] overflow-y-auto">
        <label
          v-for="group in visibleGroups"
          :key="group.id"
          class="flex cursor-pointer items-center gap-2 rounded-lg px-2 py-2 text-sm text-gray-800 hover:bg-gray-50 dark:text-gray-100 dark:hover:bg-dark-700"
          :title="group.name"
        >
          <input
            type="checkbox"
            class="h-4 w-4 shrink-0 rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-500"
            :checked="selected.has(group.id)"
            :disabled="disabled || (selected.size >= maxGroups && !selected.has(group.id))"
            @change="toggle(group.id)"
          />
          <span class="min-w-0 flex-1 truncate">{{ group.name }}</span>
          <span v-if="group.platform" class="shrink-0 text-xs text-gray-500 dark:text-gray-400">{{ platformDisplayName(group.platform) }}</span>
        </label>
      </div>
    </div>
  </div>
</template>
