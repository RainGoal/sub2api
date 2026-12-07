<template>
  <fieldset :disabled="disabled" class="badge-editor min-w-0 space-y-3" data-testid="group-badges-field">
    <legend class="input-label">{{ t('admin.groups.badges.title') }}</legend>
    <div class="flex flex-wrap items-start justify-between gap-x-3 gap-y-2">
      <div class="flex min-w-0 flex-wrap gap-1.5">
        <button
          v-for="preset in presets"
          :key="preset.key"
          type="button"
          :data-badge-preset="preset.key"
          class="badge-chip"
          :disabled="modelValue.length >= maxBadges"
          @click="add(preset)"
        >
          <Icon name="plus" size="xs" aria-hidden="true" />
          {{ t(`admin.groups.badges.presets.${preset.key}`) }}
        </button>
        <button
          type="button"
          data-badge-add
          class="badge-chip badge-chip-custom"
          :disabled="modelValue.length >= maxBadges"
          @click="add()"
        >
          <Icon name="plus" size="xs" aria-hidden="true" />
          {{ t('admin.groups.badges.custom') }}
        </button>
      </div>
      <span class="ml-auto flex-none self-center text-xs font-medium tabular-nums text-gray-500 dark:text-gray-400">
        {{ t('admin.groups.badges.count', { count: modelValue.length, max: maxBadges }) }}
      </span>
    </div>

    <div
      v-for="(badge, index) in modelValue"
      :key="index"
      :data-badge-row="index"
      class="overflow-hidden rounded-xl border border-gray-200 bg-gray-50/60 dark:border-dark-600 dark:bg-dark-900/50"
    >
      <div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 border-b border-gray-200/80 px-3 py-2 dark:border-dark-600/80 sm:px-4">
        <div class="flex min-w-0 flex-wrap items-center gap-2">
          <span class="text-xs font-medium text-gray-600 dark:text-gray-300">
            {{ t('admin.groups.badges.position', { number: index + 1 }) }}
          </span>
          <GroupDisplayBadge v-if="badge.text.trim() || badge.expires_at" :badge="badge" />
          <span v-else class="rounded border border-dashed border-gray-300 px-1.5 py-0.5 text-[11px] text-gray-500 dark:border-dark-500 dark:text-gray-400">
            {{ t('admin.groups.badges.previewPlaceholder') }}
          </span>
        </div>
        <div class="ml-auto flex flex-wrap items-center justify-end gap-2">
          <label class="flex min-w-0 items-center gap-1.5 text-xs text-gray-700 dark:text-gray-300">
            <input
              type="checkbox"
              class="checkbox shrink-0"
              :checked="badge.is_new"
              data-badge-new
              @change="update(index, { is_new: ($event.target as HTMLInputElement).checked })"
            />
            {{ t('admin.groups.badges.isNew') }}
          </label>
          <div class="flex items-center gap-0.5 border-l border-gray-200 pl-1.5 dark:border-dark-600">
            <button
              v-for="action in moveActions"
              :key="action.offset"
              type="button"
              class="badge-action"
              :data-badge-up="action.offset < 0 ? '' : undefined"
              :data-badge-down="action.offset > 0 ? '' : undefined"
              :disabled="index + action.offset < 0 || index + action.offset >= modelValue.length"
              :aria-label="t(`admin.groups.badges.${action.label}`)"
              :title="t(`admin.groups.badges.${action.label}`)"
              @click="move(index, action.offset)"
            >
              <Icon :name="action.icon" size="sm" aria-hidden="true" />
            </button>
            <button
              type="button"
              class="badge-action badge-remove"
              :aria-label="t('admin.groups.badges.remove')"
              :title="t('admin.groups.badges.remove')"
              data-badge-remove
              @click="remove(index)"
            >
              <Icon name="trash" size="sm" aria-hidden="true" />
            </button>
          </div>
        </div>
      </div>

      <div class="space-y-3 px-3 py-3 sm:px-4">
        <div class="badge-grid">
          <div class="min-w-0 space-y-1">
            <div class="flex items-baseline justify-between gap-2">
              <label :for="`${fieldId}-${index}-text`" class="badge-label">{{ t('admin.groups.badges.text') }}</label>
              <span class="badge-character-count">{{ Array.from(badge.text).length }}/{{ textLimit }}</span>
            </div>
            <div class="flex min-w-0 items-stretch gap-1.5">
              <input
                :id="`${fieldId}-${index}-text`"
                type="text"
                required
                class="input badge-control min-w-0 flex-1"
                :value="badge.text"
                data-badge-text
                @input="setText(index, 'text', $event, textLimit)"
                @change="trimText(index, 'text', $event)"
              />
              <button
                type="button"
                class="badge-icon-trigger"
                :aria-label="t('admin.groups.badges.chooseIcon')"
                :title="t('admin.groups.badges.chooseIcon')"
                :aria-expanded="pickerIndex === index"
                :aria-controls="pickerIndex === index ? pickerId : undefined"
                aria-haspopup="dialog"
                :data-badge-icon-trigger="index"
                @click="togglePicker(index, $event)"
              >
                <span v-if="badgeIconPrefix(badge.text)" aria-hidden="true">{{ badgeIconPrefix(badge.text) }}</span>
                <Icon v-else name="sparkles" size="sm" aria-hidden="true" />
                <span class="hidden lg:inline">{{ t('admin.groups.badges.chooseIcon') }}</span>
              </button>
            </div>
          </div>
          <div class="min-w-0 space-y-1">
            <div class="flex items-baseline justify-between gap-2">
              <label :for="`${fieldId}-${index}-en`" class="badge-label">{{ t('admin.groups.badges.textEn') }}</label>
              <span class="badge-character-count">{{ Array.from(badge.text_en ?? '').length }}/{{ textEnLimit }}</span>
            </div>
            <input
              :id="`${fieldId}-${index}-en`"
              type="text"
              class="input badge-control"
              :value="badge.text_en"
              data-badge-text-en
              @input="setText(index, 'text_en', $event, textEnLimit)"
              @change="trimText(index, 'text_en', $event)"
            />
          </div>
        </div>

        <div class="badge-grid badge-settings">
          <div class="min-w-0 space-y-1">
            <label :for="`${fieldId}-${index}-tone`" class="badge-label">{{ t('admin.groups.badges.tone') }}</label>
            <div class="relative">
              <span
                aria-hidden="true"
                class="pointer-events-none absolute left-2.5 top-1/2 size-3 -translate-y-1/2 rounded-full border border-current"
                :class="groupBadgeToneClasses[badge.tone]"
              ></span>
              <select
                :id="`${fieldId}-${index}-tone`"
                class="input badge-control badge-tone"
                :value="badge.tone"
                data-badge-tone
                @change="update(index, { tone: ($event.target as HTMLSelectElement).value as GroupBadgeTone })"
              >
                <option v-for="tone in tones" :key="tone" :value="tone">{{ t(`admin.groups.badges.tones.${tone}`) }}</option>
              </select>
            </div>
          </div>
          <div class="min-w-0 space-y-1">
            <label :for="`${fieldId}-${index}-expiry`" class="badge-label">{{ t('admin.groups.badges.expiry') }}</label>
            <select
              :id="`${fieldId}-${index}-expiry`"
              class="input badge-control badge-expiry"
              :value="expiryMode(index)"
              data-badge-expiry
              @change="setExpiry(index, ($event.target as HTMLSelectElement).value)"
            >
              <option value="forever">{{ t('admin.groups.badges.forever') }}</option>
              <option v-for="days in [7, 14, 30]" :key="days" :value="String(days)">{{ t('admin.groups.badges.days', { days }) }}</option>
              <option value="custom">{{ t('admin.groups.badges.customDate') }}</option>
            </select>
          </div>
          <div v-if="expiryMode(index) === 'custom'" class="badge-date-cell min-w-0 space-y-1">
            <label :for="`${fieldId}-${index}-date`" class="badge-label">{{ t('admin.groups.badges.expiresAt') }}</label>
            <input
              :id="`${fieldId}-${index}-date`"
              type="datetime-local"
              required
              class="input badge-control min-w-0"
              :value="localDate(badge.expires_at)"
              data-badge-date
              @change="setCustomDate(index, ($event.target as HTMLInputElement).value)"
            />
          </div>
        </div>
      </div>
    </div>
    <p v-if="!modelValue.length" class="input-hint">{{ t('admin.groups.badges.empty') }}</p>
  </fieldset>

  <Teleport to="body">
    <div
      v-if="pickerIndex !== null"
      :id="pickerId"
      ref="pickerPanel"
      class="fixed overflow-y-auto rounded-xl border border-gray-200 bg-white p-3 shadow-xl dark:border-dark-600 dark:bg-dark-800"
      :style="pickerStyle"
      role="dialog"
      :aria-label="t('admin.groups.badges.chooseIcon')"
      data-badge-icon-popover
    >
      <div class="mb-2 flex items-center justify-between gap-2">
        <h3 class="text-xs font-semibold text-gray-700 dark:text-gray-200">{{ t('admin.groups.badges.chooseIcon') }}</h3>
        <button
          type="button"
          class="rounded px-1.5 py-1 text-xs text-gray-600 hover:bg-gray-100 hover:text-gray-900 disabled:opacity-40 dark:text-gray-300 dark:hover:bg-dark-600 dark:hover:text-white"
          :disabled="!activeIcon"
          data-badge-icon-clear
          @click="chooseIcon('')"
        >{{ t('admin.groups.badges.clearIcon') }}</button>
      </div>
      <div class="grid grid-cols-7 gap-1">
        <button
          v-for="icon in groupBadgeIcons"
          :key="icon"
          type="button"
          class="badge-icon-option"
          :data-badge-icon="icon"
          :aria-label="t('admin.groups.badges.iconOption', { icon })"
          :aria-pressed="sameBadgeIcon(activeIcon, icon)"
          @click="chooseIcon(icon)"
        ><span aria-hidden="true">{{ icon }}</span></button>
      </div>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, useId, watch, type CSSProperties } from 'vue'
import { useI18n } from 'vue-i18n'
import type { GroupBadge, GroupBadgeTone } from '@/types'
import Icon from '@/components/icons/Icon.vue'
import enPresets from '@/i18n/locales/en/admin/groupBadgePresets'
import zhPresets from '@/i18n/locales/zh/admin/groupBadgePresets'
import { getFloatingPanelPosition } from '@/utils/floatingPanel'
import GroupDisplayBadge from './GroupDisplayBadge.vue'
import { badgeIconPrefix, groupBadgeIcons, limitBadgeText, sameBadgeIcon, setBadgeIcon } from './groupBadgeIcons'
import { groupBadgeToneClasses } from './groupBadges'

const props = withDefaults(defineProps<{ modelValue: GroupBadge[]; disabled?: boolean }>(), { disabled: false })
const emit = defineEmits<{ 'update:modelValue': [value: GroupBadge[]] }>()
const { t } = useI18n()
const fieldId = useId()
const pickerId = `${fieldId}-badge-icons`
const maxBadges = 3
const textLimit = 12
const textEnLimit = 20
const tones: GroupBadgeTone[] = ['accent', 'ok', 'info', 'warn', 'neutral']
const presets: { key: keyof typeof zhPresets; tone: GroupBadgeTone; is_new?: boolean }[] = [
  { key: 'new', tone: 'accent', is_new: true },
  { key: 'featured', tone: 'accent' },
  { key: 'promo', tone: 'warn' },
  { key: 'stable', tone: 'ok' },
  { key: 'official', tone: 'info' }
]
const moveActions = [
  { label: 'moveUp', icon: 'chevronUp', offset: -1 },
  { label: 'moveDown', icon: 'chevronDown', offset: 1 }
] as const
const expirySelections = ref<{ expiresAt: GroupBadge['expires_at']; mode: string }[]>([])
const pickerIndex = ref<number | null>(null)
const pickerPanel = shallowRef<HTMLElement | null>(null)
const pickerStyle = shallowRef<CSSProperties>({})
const activeIcon = computed(() => pickerIndex.value === null
  ? ''
  : badgeIconPrefix(props.modelValue[pickerIndex.value]?.text ?? ''))
let pickerTrigger: HTMLElement | null = null

function positionPicker() {
  if (!pickerTrigger) return
  const rect = pickerTrigger.getBoundingClientRect()
  const panelZ = Number(window.getComputedStyle(pickerTrigger.closest('.modal-overlay') ?? pickerTrigger).zIndex)
  const position = getFloatingPanelPosition(rect, window.innerWidth, window.innerHeight, {
    viewportPadding: 12, maxWidth: 304, minComfortableHeight: 165
  })
  pickerStyle.value = {
    top: position.top === null ? undefined : `${position.top}px`,
    bottom: position.bottom === null ? undefined : `${position.bottom}px`,
    left: `${position.left}px`,
    width: `${position.width}px`,
    maxHeight: `${position.maxHeight}px`,
    zIndex: Math.max(50, Number.isFinite(panelZ) ? panelZ : 0) + 1
  }
}

function onPickerOutside(event: PointerEvent) {
  if (!(event.target instanceof Node)) return
  if (pickerTrigger?.contains(event.target) || pickerPanel.value?.contains(event.target)) return
  closePicker()
}

function onPickerEscape(event: KeyboardEvent) {
  if (event.key !== 'Escape' || event.isComposing) return
  event.preventDefault()
  event.stopImmediatePropagation()
  closePicker(true)
}

function closePicker(restoreFocus = false) {
  if (pickerIndex.value === null) return
  if (restoreFocus) pickerTrigger?.focus({ preventScroll: true })
  pickerIndex.value = null
  pickerTrigger = null
  document.removeEventListener('pointerdown', onPickerOutside, true)
  document.removeEventListener('keydown', onPickerEscape, true)
  window.removeEventListener('resize', positionPicker)
  window.removeEventListener('scroll', positionPicker, true)
}

async function togglePicker(index: number, event: MouseEvent) {
  const wasOpen = pickerIndex.value === index
  closePicker()
  if (wasOpen || props.disabled || !(event.currentTarget instanceof HTMLElement)) return
  pickerTrigger = event.currentTarget
  pickerIndex.value = index
  positionPicker()
  document.addEventListener('pointerdown', onPickerOutside, true)
  document.addEventListener('keydown', onPickerEscape, true)
  window.addEventListener('resize', positionPicker)
  window.addEventListener('scroll', positionPicker, true)
  await nextTick()
  const panel = pickerPanel.value
  const first = panel?.querySelector<HTMLElement>('[data-badge-icon][aria-pressed="true"]')
    ?? panel?.querySelector<HTMLElement>('[data-badge-icon]')
  first?.focus({ preventScroll: true })
}

function chooseIcon(icon: string) {
  const index = pickerIndex.value
  if (index === null || !props.modelValue[index] || props.disabled) return
  update(index, { text: setBadgeIcon(props.modelValue[index].text, icon, textLimit) })
  closePicker(true)
}

watch(() => props.disabled, disabled => {
  if (disabled) closePicker()
})
watch(() => props.modelValue.length, () => closePicker())
onBeforeUnmount(() => closePicker())

function expiryMode(index: number) {
  const selection = expirySelections.value[index]
  const expiresAt = props.modelValue[index].expires_at
  return selection && selection.expiresAt === expiresAt ? selection.mode : expiresAt ? 'custom' : 'forever'
}

function update(index: number, changes: Partial<GroupBadge>) {
  if (props.disabled) return
  emit('update:modelValue', props.modelValue.map((badge, i) => i === index ? { ...badge, ...changes } : badge))
}

function add(preset?: (typeof presets)[number]) {
  if (props.disabled || props.modelValue.length >= maxBadges) return
  const badge: GroupBadge = preset
    ? { text: zhPresets[preset.key], text_en: enPresets[preset.key], tone: preset.tone, ...(preset.is_new ? { is_new: true } : {}) }
    : { text: '', text_en: '', tone: 'neutral' }
  const expiresAt = badge.is_new ? new Date(Date.now() + 7 * 86400000).toISOString() : undefined
  expirySelections.value[props.modelValue.length] = { expiresAt, mode: expiresAt ? '7' : 'forever' }
  emit('update:modelValue', [...props.modelValue, { ...badge, ...(expiresAt ? { expires_at: expiresAt } : {}) }])
}

function setText(index: number, field: 'text' | 'text_en', event: Event, limit: number) {
  const input = event.target as HTMLInputElement
  const value = limitBadgeText(input.value, limit)
  input.value = value
  update(index, { [field]: value })
}

function trimText(index: number, field: 'text' | 'text_en', event: Event) {
  update(index, { [field]: (event.target as HTMLInputElement).value.trim() })
}

function setExpiry(index: number, mode: string) {
  const expiresAt = mode === 'forever' ? undefined : mode === 'custom'
    ? props.modelValue[index].expires_at : new Date(Date.now() + Number(mode) * 86400000).toISOString()
  expirySelections.value[index] = { expiresAt, mode }
  update(index, { expires_at: expiresAt })
}

function localDate(value: GroupBadge['expires_at']) {
  if (!value) return ''
  const date = new Date(value)
  if (!Number.isFinite(date.getTime())) return ''
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
}

function setCustomDate(index: number, value: string) {
  const date = new Date(value)
  if (!Number.isFinite(date.getTime())) return
  const expiresAt = date.toISOString()
  expirySelections.value[index] = { expiresAt, mode: 'custom' }
  update(index, { expires_at: expiresAt })
}

function move(index: number, offset: number) {
  const target = index + offset
  if (props.disabled || target < 0 || target >= props.modelValue.length) return
  closePicker()
  const badges = [...props.modelValue]
  ;[badges[index], badges[target]] = [badges[target], badges[index]]
  ;[expirySelections.value[index], expirySelections.value[target]] = [expirySelections.value[target], expirySelections.value[index]]
  emit('update:modelValue', badges)
}

function remove(index: number) {
  if (props.disabled) return
  expirySelections.value.splice(index, 1)
  emit('update:modelValue', props.modelValue.filter((_, i) => i !== index))
}
</script>

<style scoped>
.badge-chip {
  @apply inline-flex min-h-7 flex-none items-center gap-1 whitespace-nowrap rounded-md border border-gray-200 bg-white px-2 text-xs font-medium text-gray-700 transition-colors hover:border-primary-300 hover:bg-primary-50 disabled:cursor-not-allowed disabled:opacity-40 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-200 dark:hover:border-primary-700 dark:hover:bg-primary-900/30;
}

.badge-chip-custom {
  @apply border-dashed border-gray-300 bg-transparent dark:border-dark-500 dark:bg-transparent;
}

.badge-action {
  @apply inline-grid size-7 flex-none place-items-center rounded-md text-gray-500 transition-colors enabled:hover:bg-gray-200/70 enabled:hover:text-gray-900 disabled:opacity-35 dark:text-gray-400 dark:enabled:hover:bg-dark-600 dark:enabled:hover:text-white;
}

.badge-remove {
  @apply enabled:hover:bg-red-50 enabled:hover:text-red-600 dark:enabled:hover:bg-red-900/25 dark:enabled:hover:text-red-300;
}

.badge-grid {
  @apply grid min-w-0 gap-x-4 gap-y-3;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 13rem), 1fr));
}

.badge-settings {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}

.badge-date-cell {
  @apply col-span-2;
}

.badge-label {
  @apply block text-xs font-medium text-gray-700 dark:text-gray-200;
}

.badge-character-count {
  @apply flex-none text-[11px] tabular-nums text-gray-500 dark:text-gray-400;
}

.badge-editor .badge-control {
  @apply h-9 max-w-full rounded-lg px-2.5 py-1 text-sm;
}

.badge-editor .badge-tone {
  @apply pl-7;
}

.badge-icon-trigger {
  @apply inline-flex min-w-9 flex-none items-center justify-center gap-1.5 rounded-lg border border-gray-200 bg-white px-2 text-xs font-medium text-gray-700 transition-colors hover:border-primary-300 hover:bg-primary-50 aria-expanded:border-primary-400 aria-expanded:bg-primary-50 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-200 dark:hover:border-primary-700 dark:hover:bg-primary-900/30 dark:aria-expanded:border-primary-700 dark:aria-expanded:bg-primary-900/30;
}

.badge-icon-option {
  @apply grid aspect-square min-w-0 place-items-center rounded-md border border-transparent text-base transition-colors hover:bg-gray-100 aria-pressed:border-primary-400 aria-pressed:bg-primary-50 dark:hover:bg-dark-700 dark:aria-pressed:border-primary-600 dark:aria-pressed:bg-primary-900/30;
}

.badge-icon-option > span {
  @apply motion-safe:transition-transform;
}

@media (prefers-reduced-motion: no-preference) {
  .badge-icon-option:hover > span {
    transform: scale(1.18);
  }
}

@media (min-width: 640px) {
  .badge-date-cell {
    @apply col-start-2 col-span-1;
  }
}
</style>
