<template>
  <fieldset :disabled="disabled" class="min-w-0 space-y-2" data-testid="group-badges-field">
    <legend class="input-label">{{ t('admin.groups.badges.title') }}</legend>
    <div class="flex flex-wrap items-center gap-1.5">
      <button
        v-for="preset in presets"
        :key="preset.key"
        type="button"
        :data-badge-preset="preset.key"
        class="rounded border border-gray-200 px-2 py-1 text-xs text-gray-600 hover:bg-gray-50 disabled:cursor-not-allowed disabled:opacity-40 dark:border-dark-600 dark:text-gray-300 dark:hover:bg-dark-700"
        :disabled="modelValue.length >= 3"
        @click="add(preset)"
      >+ {{ t(`admin.groups.badges.presets.${preset.key}`) }}</button>
      <button
        type="button"
        data-badge-add
        class="rounded px-2 py-1 text-xs text-gray-500 hover:bg-gray-50 disabled:cursor-not-allowed disabled:opacity-40 dark:text-gray-400 dark:hover:bg-dark-700"
        :disabled="modelValue.length >= 3"
        @click="add()"
      >+ {{ t('admin.groups.badges.custom') }}</button>
    </div>
    <div v-for="(badge, index) in modelValue" :key="index" class="flex flex-wrap items-start gap-1.5" :data-badge-row="index">
      <input
        type="text" required
        class="input h-8 min-w-0 flex-1 basis-24 px-2 py-1 text-xs"
        :aria-label="t('admin.groups.badges.text')"
        :placeholder="t('admin.groups.badges.text')"
        :value="badge.text"
        data-badge-text
        @input="setText(index, 'text', $event, 12)"
        @change="trimText(index, 'text', $event)"
      />
      <input
        type="text"
        class="input h-8 min-w-0 flex-1 basis-28 px-2 py-1 text-xs"
        :aria-label="t('admin.groups.badges.textEn')"
        :placeholder="t('admin.groups.badges.textEn')"
        :value="badge.text_en"
        data-badge-text-en
        @input="setText(index, 'text_en', $event, 20)"
        @change="trimText(index, 'text_en', $event)"
      />
      <select
        class="input h-8 w-20 px-1.5 py-1 text-xs"
        :aria-label="t('admin.groups.badges.tone')"
        :value="badge.tone"
        data-badge-tone
        @change="update(index, { tone: ($event.target as HTMLSelectElement).value as GroupBadgeTone })"
      >
        <option v-for="tone in tones" :key="tone" :value="tone">{{ t(`admin.groups.badges.tones.${tone}`) }}</option>
      </select>
      <div class="flex h-8 max-w-28 items-center overflow-hidden"><GroupDisplayBadge :badge="badge" /></div>
      <label class="flex h-8 shrink-0 items-center gap-1 whitespace-nowrap text-xs text-gray-600 dark:text-gray-300">
        <input type="checkbox" class="checkbox" :checked="badge.is_new" data-badge-new @change="update(index, { is_new: ($event.target as HTMLInputElement).checked })" />
        {{ t('admin.groups.badges.isNew') }}
      </label>
      <div class="space-y-1">
        <select
          class="input h-8 w-24 px-1.5 py-1 text-xs"
          :aria-label="t('admin.groups.badges.expiry')"
          :value="expiryMode(index)"
          data-badge-expiry
          @change="setExpiry(index, ($event.target as HTMLSelectElement).value)"
        >
          <option value="forever">{{ t('admin.groups.badges.forever') }}</option>
          <option v-for="days in [7, 14, 30]" :key="days" :value="String(days)">{{ t('admin.groups.badges.days', { days }) }}</option>
          <option value="custom">{{ t('admin.groups.badges.customDate') }}</option>
        </select>
        <input
          v-if="expiryMode(index) === 'custom'"
          type="datetime-local" required
          class="input h-8 w-44 px-1.5 py-1 text-xs"
          :aria-label="t('admin.groups.badges.customDate')"
          :value="localDate(badge.expires_at)"
          data-badge-date
          @change="setCustomDate(index, ($event.target as HTMLInputElement).value)"
        />
      </div>
      <div class="flex h-8 shrink-0 items-center">
        <button type="button" class="rounded p-1 text-gray-400 hover:text-gray-700 disabled:opacity-30 dark:hover:text-gray-200" :disabled="index === 0" :aria-label="t('admin.groups.badges.moveUp')" data-badge-up @click="move(index, -1)"><Icon name="chevronUp" size="sm" /></button>
        <button type="button" class="rounded p-1 text-gray-400 hover:text-gray-700 disabled:opacity-30 dark:hover:text-gray-200" :disabled="index === modelValue.length - 1" :aria-label="t('admin.groups.badges.moveDown')" data-badge-down @click="move(index, 1)"><Icon name="chevronDown" size="sm" /></button>
        <button type="button" class="rounded p-1 text-gray-400 hover:text-red-600 dark:hover:text-red-400" :aria-label="t('admin.groups.badges.remove')" data-badge-remove @click="remove(index)"><Icon name="x" size="sm" /></button>
      </div>
    </div>
    <p v-if="!modelValue.length" class="input-hint">{{ t('admin.groups.badges.empty') }}</p>
  </fieldset>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { GroupBadge, GroupBadgeTone } from '@/types'
import Icon from '@/components/icons/Icon.vue'
import GroupDisplayBadge from './GroupDisplayBadge.vue'

const props = withDefaults(defineProps<{ modelValue: GroupBadge[]; disabled?: boolean }>(), { disabled: false })
const emit = defineEmits<{ 'update:modelValue': [value: GroupBadge[]] }>()
const { t } = useI18n()
const tones: GroupBadgeTone[] = ['accent', 'ok', 'info', 'warn', 'neutral']
const presets: { key: string; text: string; text_en: string; tone: GroupBadgeTone; is_new?: boolean }[] = [
  { key: 'new', text: '上新', text_en: 'New', tone: 'accent', is_new: true },
  { key: 'featured', text: '推荐', text_en: 'Featured', tone: 'accent' },
  { key: 'promo', text: '特惠', text_en: 'Promo', tone: 'warn' },
  { key: 'stable', text: '高稳', text_en: 'Stable', tone: 'ok' },
  { key: 'official', text: '官转', text_en: 'Official', tone: 'info' }
]
const expirySelections = ref<{ expiresAt: GroupBadge['expires_at']; mode: string }[]>([])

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
  if (props.disabled || props.modelValue.length >= 3) return
  const { key: _key, ...badge } = preset ?? { key: '', text: '', text_en: '', tone: 'neutral' as const }
  const expiresAt = badge.is_new ? new Date(Date.now() + 7 * 86400000).toISOString() : undefined
  expirySelections.value[props.modelValue.length] = { expiresAt, mode: expiresAt ? '7' : 'forever' }
  emit('update:modelValue', [...props.modelValue, { ...badge, ...(expiresAt ? { expires_at: expiresAt } : {}) }])
}

function setText(index: number, field: 'text' | 'text_en', event: Event, limit: number) {
  const input = event.target as HTMLInputElement
  const value = Array.from(input.value).slice(0, limit).join('')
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
