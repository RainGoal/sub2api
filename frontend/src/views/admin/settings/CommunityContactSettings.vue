<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import type { CommunityContactItem, CommunityContactScene, CommunityLocalizedText } from '@/types'
import {
  communityContactItemLimit,
  communityContactLocales,
  communityContactScenes,
  communityContactTextLimits,
  nextCommunityContactItemID,
  normalizeCommunityContactItem,
  type CommunityContactForm,
  type CommunityContactValidationError,
} from './communityContact'

const props = defineProps<{
  modelValue: CommunityContactForm
  disabled?: boolean
  error?: CommunityContactValidationError | null
}>()
const emit = defineEmits<{ 'update:modelValue': [value: CommunityContactForm] }>()
const { t, locale } = useI18n()
const i18n = 'admin.settings.site.communityContact'
const contactFields = ['group_number', 'invite_url', 'qr_image_url'] as const
const expanded = ref(new Set<string>())
const atLimit = computed(() => props.modelValue.items.length >= communityContactItemLimit)
const errorMessage = computed(() => props.error
  ? t(`${i18n}.errors.${props.error.message}`, { limit: props.error.limit })
  : '')

watch(() => props.modelValue.items, (items, previous) => {
  const first = items[0]
  if (first && !previous?.length) expanded.value.add(first.id)
}, { immediate: true })

watch(() => props.error, (error) => {
  const item = error?.itemIndex === undefined ? undefined : props.modelValue.items[error.itemIndex]
  if (item) expanded.value.add(item.id)
}, { immediate: true })

function fieldId(field: string) {
  return `community-contact-${field}`
}

function errorId(field: string) {
  return props.error?.field === field ? `${fieldId(field)}-error` : undefined
}

function preview(text: CommunityLocalizedText) {
  return locale.value?.startsWith('zh') ? text['zh-CN'] || text['en-US'] : text['en-US'] || text['zh-CN']
}

function readInput(event: Event) {
  return (event.target as HTMLInputElement | HTMLTextAreaElement).value
}

function updateNotice(language: keyof CommunityLocalizedText, event: Event) {
  emit('update:modelValue', {
    ...props.modelValue,
    notice: { ...props.modelValue.notice, [language]: readInput(event) },
  })
}

function updateItems(items: CommunityContactItem[]) {
  emit('update:modelValue', {
    ...props.modelValue,
    items: items.map((item, sort_order) => ({ ...item, sort_order })),
  })
}

function updateItem(index: number, change: Partial<CommunityContactItem>) {
  updateItems(props.modelValue.items.map((item, position) => position === index ? { ...item, ...change } : item))
}

function addItem() {
  if (atLimit.value) return
  const items = props.modelValue.items
  const id = nextCommunityContactItemID(new Set(items.map((item) => item.id)))
  expanded.value.add(id)
  updateItems([...items, normalizeCommunityContactItem({ id })])
}

function moveItem(index: number, direction: -1 | 1) {
  const items = [...props.modelValue.items]
  const item = items[index]
  if (!item || !items[index + direction]) return
  items.splice(index, 1)
  items.splice(index + direction, 0, item)
  updateItems(items)
}

function removeItem(index: number, id: string) {
  expanded.value.delete(id)
  updateItems(props.modelValue.items.filter((_, position) => position !== index))
}

function toggleExpanded(id: string) {
  if (expanded.value.has(id)) expanded.value.delete(id)
  else expanded.value.add(id)
}

function toggleScene(index: number, item: CommunityContactItem, scene: CommunityContactScene, event: Event) {
  const current = item.default_for ?? []
  const checked = (event.target as HTMLInputElement).checked
  updateItem(index, { default_for: checked ? [...current, scene] : current.filter((entry) => entry !== scene) })
}
</script>

<template>
  <fieldset
    :disabled="disabled"
    aria-labelledby="community-contact-title"
    class="min-w-0 space-y-5 border-t border-gray-100 pt-4 dark:border-dark-700"
    data-testid="community-contact-settings"
  >
    <div>
      <h3 id="community-contact-title" class="text-sm font-medium text-gray-900 dark:text-white">
        {{ t(`${i18n}.title`) }}
      </h3>
      <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t(`${i18n}.hint`) }}</p>
    </div>

    <div>
      <h4 class="text-sm font-medium text-gray-900 dark:text-white">{{ t(`${i18n}.notice`) }}</h4>
      <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t(`${i18n}.noticeHint`) }}</p>
      <div class="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div v-for="language in communityContactLocales" :key="language" class="min-w-0">
          <label :for="fieldId(`notice.${language}`)" class="mb-1.5 block text-sm text-gray-700 dark:text-gray-300">
            {{ t(`${i18n}.languages.${language}`) }}
          </label>
          <textarea
            :id="fieldId(`notice.${language}`)"
            :value="modelValue.notice[language]"
            rows="2"
            class="input resize-y"
            :aria-invalid="error?.field === `notice.${language}`"
            :aria-describedby="errorId(`notice.${language}`)"
            @input="updateNotice(language, $event)"
          />
          <p v-if="errorId(`notice.${language}`)" :id="errorId(`notice.${language}`)" role="alert" class="mt-1 text-xs text-red-600 dark:text-red-400">
            {{ errorMessage }}
          </p>
        </div>
      </div>
    </div>

    <div>
      <div class="flex flex-wrap items-center justify-between gap-2">
        <h4 :id="fieldId('items')" tabindex="-1" class="text-sm font-medium text-gray-900 dark:text-white">
          {{ t(`${i18n}.items`) }}
        </h4>
        <button
          v-if="modelValue.items.length"
          type="button"
          class="btn btn-secondary btn-sm gap-1.5"
          :disabled="atLimit"
          :title="atLimit ? t(`${i18n}.errors.tooManyItems`, { limit: communityContactItemLimit }) : undefined"
          data-testid="community-contact-add"
          @click="addItem"
        >
          <Icon name="plus" size="sm" aria-hidden="true" />
          {{ t(`${i18n}.add`) }}
        </button>
      </div>
      <p v-if="errorId('items')" :id="errorId('items')" role="alert" class="mt-1 text-xs text-red-600 dark:text-red-400">
        {{ errorMessage }}
      </p>

      <div v-if="!modelValue.items.length" class="mt-3 rounded-lg border border-dashed border-gray-200 px-4 py-5 text-center dark:border-dark-600">
        <p class="mb-3 text-sm text-gray-500 dark:text-gray-400">{{ t(`${i18n}.empty`) }}</p>
        <button type="button" class="btn btn-secondary btn-sm gap-1.5" data-testid="community-contact-add" @click="addItem">
          <Icon name="plus" size="sm" aria-hidden="true" />
          {{ t(`${i18n}.add`) }}
        </button>
      </div>

      <div v-else class="mt-3 space-y-3">
        <article
          v-for="(item, index) in modelValue.items"
          :key="item.id"
          :aria-labelledby="fieldId(`items.${index}.title`)"
          class="rounded-lg border border-gray-200 dark:border-dark-600"
          data-testid="community-contact-item"
        >
          <div class="flex flex-wrap items-center justify-between gap-x-3 gap-y-2 px-3 py-2.5">
            <div class="flex min-w-0 flex-wrap items-center gap-2">
              <span class="text-xs tabular-nums text-gray-500 dark:text-gray-400">{{ index + 1 }}.</span>
              <h5 :id="fieldId(`items.${index}.title`)" class="min-w-0 break-words text-sm font-medium text-gray-900 dark:text-white">
                {{ preview(item.title) || t(`${i18n}.untitled`) }}
              </h5>
              <span v-if="preview(item.tag)" class="badge badge-gray break-all">{{ preview(item.tag) }}</span>
              <span v-if="preview(item.badge)" class="badge badge-primary break-all">{{ preview(item.badge) }}</span>
            </div>
            <div class="flex flex-wrap items-center gap-1 [&_svg]:pointer-events-none">
              <span class="mr-1 text-xs text-gray-500 dark:text-gray-400">{{ t(`${i18n}.enabled`) }}</span>
              <Toggle :model-value="item.enabled" :aria-label="t(`${i18n}.enabled`)" class="mr-2" @update:model-value="updateItem(index, { enabled: $event })" />
              <button
                type="button"
                class="btn btn-ghost h-9 w-9 p-0"
                :disabled="index === 0"
                :aria-label="t(`${i18n}.moveUp`)"
                :title="t(`${i18n}.moveUp`)"
                @click="moveItem(index, -1)"
              ><Icon name="arrowUp" size="sm" aria-hidden="true" /></button>
              <button
                type="button"
                class="btn btn-ghost h-9 w-9 p-0"
                :disabled="index === modelValue.items.length - 1"
                :aria-label="t(`${i18n}.moveDown`)"
                :title="t(`${i18n}.moveDown`)"
                @click="moveItem(index, 1)"
              ><Icon name="arrowDown" size="sm" aria-hidden="true" /></button>
              <button
                :id="fieldId(`items.${index}.id`)"
                type="button"
                class="btn btn-ghost h-9 w-9 p-0"
                :aria-expanded="expanded.has(item.id)"
                :aria-controls="fieldId(`item-${item.id}`)"
                :aria-describedby="errorId(`items.${index}.id`)"
                :aria-label="t(`${i18n}.${expanded.has(item.id) ? 'collapse' : 'expand'}`)"
                :title="t(`${i18n}.${expanded.has(item.id) ? 'collapse' : 'expand'}`)"
                @click="toggleExpanded(item.id)"
              ><Icon :name="expanded.has(item.id) ? 'chevronUp' : 'chevronDown'" size="sm" aria-hidden="true" /></button>
              <button
                type="button"
                class="btn btn-ghost h-9 w-9 p-0 text-red-600 dark:text-red-400"
                :aria-label="t(`${i18n}.remove`)"
                :title="t(`${i18n}.remove`)"
                @click="removeItem(index, item.id)"
              ><Icon name="trash" size="sm" aria-hidden="true" /></button>
            </div>
          </div>

          <div
            v-show="expanded.has(item.id)"
            :id="fieldId(`item-${item.id}`)"
            class="space-y-4 border-t border-gray-100 px-3 py-4 dark:border-dark-700"
          >
            <p v-if="errorId(`items.${index}.id`)" :id="errorId(`items.${index}.id`)" role="alert" class="text-xs text-red-600 dark:text-red-400">
              {{ errorMessage }}
            </p>
            <div v-for="[field] in communityContactTextLimits" :key="field" class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div v-for="language in communityContactLocales" :key="language" class="min-w-0">
                <label :for="fieldId(`items.${index}.${field}.${language}`)" class="mb-1.5 block text-sm text-gray-700 dark:text-gray-300">
                  {{ t(`${i18n}.fieldLabels.${field}`, { language: t(`${i18n}.languages.${language}`) }) }}
                </label>
                <component
                  :is="field === 'description' ? 'textarea' : 'input'"
                  :id="fieldId(`items.${index}.${field}.${language}`)"
                  :value="item[field][language]"
                  :type="field === 'description' ? undefined : 'text'"
                  :rows="field === 'description' ? 3 : undefined"
                  :placeholder="field === 'number_label' ? t(`${i18n}.numberLabelDefault.${language}`) : undefined"
                  class="input"
                  :class="{ 'resize-y': field === 'description' }"
                  :aria-invalid="error?.field === `items.${index}.${field}.${language}`"
                  :aria-describedby="errorId(`items.${index}.${field}.${language}`)"
                  @input="updateItem(index, { [field]: { ...item[field], [language]: readInput($event) } })"
                />
                <p
                  v-if="errorId(`items.${index}.${field}.${language}`)"
                  :id="errorId(`items.${index}.${field}.${language}`)"
                  role="alert"
                  class="mt-1 text-xs text-red-600 dark:text-red-400"
                >{{ errorMessage }}</p>
              </div>
            </div>

            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div v-for="field in contactFields" :key="field" class="min-w-0" :class="{ 'sm:col-span-2': field === 'group_number' }">
                <label :for="fieldId(`items.${index}.${field}`)" class="mb-1.5 block text-sm text-gray-700 dark:text-gray-300">
                  {{ t(`${i18n}.fieldLabels.${field}`) }}
                </label>
                <input
                  :id="fieldId(`items.${index}.${field}`)"
                  :value="item[field]"
                  type="text"
                  :inputmode="field === 'group_number' ? 'text' : 'url'"
                  class="input"
                  :class="{ 'max-w-sm': field === 'group_number' }"
                  :aria-invalid="error?.field === `items.${index}.${field}`"
                  :aria-describedby="errorId(`items.${index}.${field}`) ?? `${fieldId(`items.${index}.${field}`)}-hint`"
                  @input="updateItem(index, { [field]: readInput($event) })"
                />
                <p :id="`${fieldId(`items.${index}.${field}`)}-hint`" class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                  {{ t(`${i18n}.hints.${field}`) }}
                </p>
                <p v-if="errorId(`items.${index}.${field}`)" :id="errorId(`items.${index}.${field}`)" role="alert" class="mt-1 text-xs text-red-600 dark:text-red-400">
                  {{ errorMessage }}
                </p>
              </div>
            </div>

            <fieldset
              :id="fieldId(`items.${index}.default_for`)"
              :aria-describedby="errorId(`items.${index}.default_for`) ?? `${fieldId(`items.${index}.default_for`)}-hint`"
              tabindex="-1"
            >
              <legend class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t(`${i18n}.scenesTitle`) }}</legend>
              <p :id="`${fieldId(`items.${index}.default_for`)}-hint`" class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t(`${i18n}.scenesHint`) }}
              </p>
              <div class="mt-2 flex flex-wrap gap-x-4 gap-y-2">
                <label v-for="scene in communityContactScenes" :key="scene" class="inline-flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
                  <input
                    type="checkbox"
                    :checked="item.default_for?.includes(scene)"
                    class="rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-500 dark:bg-dark-700"
                    @change="toggleScene(index, item, scene, $event)"
                  />
                  {{ t(`${i18n}.scenes.${scene}`) }}
                </label>
              </div>
              <p v-if="errorId(`items.${index}.default_for`)" :id="errorId(`items.${index}.default_for`)" role="alert" class="mt-1 text-xs text-red-600 dark:text-red-400">
                {{ errorMessage }}
              </p>
            </fieldset>
          </div>
        </article>
      </div>
    </div>
  </fieldset>
</template>
