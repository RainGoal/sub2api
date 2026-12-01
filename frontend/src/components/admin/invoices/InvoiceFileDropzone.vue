<template>
  <div class="space-y-2" data-testid="invoice-file-dropzone">
    <div
      v-if="!modelValue"
      class="flex flex-col items-center justify-center gap-1.5 rounded-lg border-2 border-dashed px-4 py-5 text-center transition-colors"
      :class="[
        dragging
          ? 'border-primary-400 bg-primary-50/60 dark:border-primary-600 dark:bg-primary-900/15'
          : 'border-gray-300 dark:border-dark-600',
        disabled ? 'cursor-not-allowed opacity-60' : 'cursor-pointer hover:border-gray-400 dark:hover:border-dark-500'
      ]"
      role="button"
      :tabindex="disabled ? -1 : 0"
      :aria-disabled="disabled"
      :aria-label="t('admin.invoices.file.choose')"
      @click="openPicker"
      @keydown.enter.prevent="openPicker"
      @keydown.space.prevent="openPicker"
      @dragenter.prevent="onDragEnter"
      @dragover.prevent="onDragEnter"
      @dragleave.prevent="dragging = false"
      @drop.prevent="onDrop"
    >
      <Icon name="upload" size="lg" class="text-gray-400 dark:text-gray-500" />
      <p class="text-sm font-medium text-gray-700 dark:text-gray-200">{{ t('admin.invoices.file.dropHint') }}</p>
      <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.invoices.file.limitHint') }}</p>
    </div>

    <div
      v-else
      class="flex items-center gap-3 rounded-lg border border-gray-200 bg-gray-50 px-3 py-2.5 dark:border-dark-600 dark:bg-dark-800"
      data-testid="invoice-file-selected"
    >
      <Icon name="document" size="md" class="flex-shrink-0 text-gray-400" />
      <div class="min-w-0 flex-1">
        <p class="truncate text-sm font-medium text-gray-900 dark:text-white" :title="modelValue.name">{{ modelValue.name }}</p>
        <p class="text-xs text-gray-500 dark:text-gray-400">{{ formatInvoiceFileSize(modelValue.size) }}</p>
        <div v-if="progress !== null" class="mt-1.5 h-1.5 overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600">
          <div class="h-full rounded-full bg-primary-500 transition-all" :style="{ width: `${progress}%` }"></div>
        </div>
      </div>
      <button
        type="button"
        class="btn btn-ghost btn-sm"
        :disabled="disabled"
        :aria-label="t('admin.invoices.file.remove')"
        @click="emit('update:modelValue', null)"
      >
        <Icon name="x" size="sm" />
      </button>
    </div>

    <p v-if="error" role="alert" class="text-xs text-red-600 dark:text-red-400" data-testid="invoice-file-error">
      {{ t(`admin.invoices.file.errors.${error}`) }}
    </p>

    <input
      ref="inputRef"
      type="file"
      class="hidden"
      accept=".pdf,.ofd,application/pdf,application/ofd"
      data-testid="invoice-file-input"
      @change="onPick"
    />
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { formatInvoiceFileSize, validateInvoiceFile, type InvoiceFileError } from '@/utils/invoice'

const props = defineProps<{
  modelValue: File | null
  disabled?: boolean
  progress?: number | null
}>()

const emit = defineEmits<{ (e: 'update:modelValue', file: File | null): void }>()

const { t } = useI18n()
const inputRef = ref<HTMLInputElement | null>(null)
const dragging = ref(false)
const error = ref<InvoiceFileError | 'multiple'>('')

function accept(files: FileList | null | undefined) {
  const file = files?.[0]
  if (!file) return
  if ((files?.length ?? 0) > 1) {
    error.value = 'multiple'
    return
  }
  const problem = validateInvoiceFile(file)
  error.value = problem
  if (!problem) emit('update:modelValue', file)
}

function openPicker() {
  if (props.disabled) return
  inputRef.value?.click()
}

function onPick(event: Event) {
  const input = event.target as HTMLInputElement
  accept(input.files)
  // Allow picking the same file again after removing it.
  input.value = ''
}

function onDragEnter() {
  if (!props.disabled) dragging.value = true
}

function onDrop(event: DragEvent) {
  dragging.value = false
  if (props.disabled) return
  accept(event.dataTransfer?.files)
}
</script>
