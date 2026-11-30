<template>
  <fieldset class="space-y-3 rounded-lg border border-gray-200 px-4 pb-4 dark:border-dark-600">
    <legend class="px-1 text-sm font-medium text-gray-900 dark:text-white">
      {{ t('admin.userPermissions.title') }}
    </legend>
    <div v-if="!options.length" class="text-sm text-gray-500 dark:text-gray-400" role="status">
      {{ unavailable ? t('admin.userPermissions.loadError') : t('common.loading') }}
    </div>
    <div v-for="(permissions, module) in modules" :key="module">
      <p class="mb-2 text-xs font-medium text-gray-500 dark:text-gray-400">
        {{ permissions[0]?.moduleLabel }}
      </p>
      <div class="grid gap-x-4 gap-y-3 sm:grid-cols-2">
        <label v-for="permission in permissions" :key="permission.code" class="flex items-start gap-2 text-sm">
          <input
            type="checkbox"
            class="mt-0.5 rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-500 dark:bg-dark-800"
            :checked="modelValue.includes(permission.code)"
            :disabled="requiredCodes.has(permission.code)"
            :value="permission.code"
            @change="setPermission(permission, ($event.target as HTMLInputElement).checked)"
          />
          <span class="min-w-0 break-words text-gray-800 dark:text-gray-100">
            {{ permission.label }}
            <span v-if="permission.sensitiveHint" class="mt-0.5 block text-xs text-amber-700 dark:text-amber-300">
              {{ permission.sensitiveHint }}
            </span>
            <span v-if="requiredCodes.has(permission.code)" class="mt-0.5 block text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.userPermissions.required') }}
            </span>
          </span>
        </label>
      </div>
    </div>
  </fieldset>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { UserPermissionDefinition } from '@/api/admin/users'

export interface UserPermissionOption extends UserPermissionDefinition {
  label: string
  moduleLabel: string
  sensitiveHint?: string
}

const props = defineProps<{ modelValue: string[]; options: UserPermissionOption[]; unavailable: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: string[]] }>()
const { t } = useI18n()

const modules = computed(() => {
  const groups: Record<string, UserPermissionOption[]> = Object.create(null)
  for (const permission of props.options) {
    (groups[permission.module] ??= []).push(permission)
  }
  return groups
})
const requiredCodes = computed(() => new Set(props.options
  .filter(permission => props.modelValue.includes(permission.code))
  .flatMap(permission => permission.requires)))

function setPermission(permission: UserPermissionOption, checked: boolean) {
  const next = new Set(props.modelValue)
  if (checked) {
    next.add(permission.code)
    permission.requires.forEach(code => next.add(code))
  } else if (!requiredCodes.value.has(permission.code)) {
    next.delete(permission.code)
  }
  emit('update:modelValue', [...next])
}
</script>
