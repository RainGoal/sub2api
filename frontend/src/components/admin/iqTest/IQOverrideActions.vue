<template>
  <div class="flex flex-wrap items-center gap-2 text-xs">
    <button v-if="manual" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="override('auto')">
      {{ t('admin.iqTests.returnAuto') }}
    </button>
    <template v-else>
      <button type="button" class="btn btn-primary btn-sm" :disabled="busy || invalidGroup" @click="override('release')">
        <template v-if="groupId !== undefined">{{ t(schedulable ? 'admin.iqTests.releaseGroup' : 'admin.iqTests.releaseGroupOnly') }}</template>
        <template v-else>{{ t(schedulable ? 'admin.iqTests.release' : 'admin.iqTests.releaseOnly') }}</template>
      </button>
      <span v-if="!schedulable" class="text-amber-700 dark:text-amber-300">{{ t('admin.iqTests.stillStopped') }}</span>
      <button v-if="!compact" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="override('hold')">
        {{ t('admin.iqTests.hold') }}
      </button>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { iqTestsAPI } from '@/api/admin/iqTests'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'

const props = defineProps<{ accountId: number; groupId?: number; manual?: boolean; schedulable: boolean; compact?: boolean }>()
const invalidGroup = computed(() => props.groupId !== undefined && (!Number.isSafeInteger(props.groupId) || props.groupId <= 0))
const emit = defineEmits<{ changed: [] }>()
const { t } = useI18n()
const app = useAppStore()
const busy = ref(false)

async function override(action: 'release' | 'hold' | 'auto') {
  if (busy.value) return
  busy.value = true
  try {
    if (action === 'release' && props.groupId !== undefined) {
      if (invalidGroup.value) return
      await iqTestsAPI.overrideAccount(props.accountId, action, props.groupId)
      app.showSuccess(t('admin.iqTests.groupReleased', { id: props.groupId }))
    } else {
      await iqTestsAPI.overrideAccount(props.accountId, action)
      app.showSuccess(t(action === 'auto' ? 'admin.iqTests.autoRestored' : 'admin.iqTests.releasedIQ'))
    }
    emit('changed')
  } catch (err) {
    app.showError(err && typeof err === 'object' && 'status' in err && err.status === 403
      ? t('admin.iqTests.forbidden')
      : extractApiErrorMessage(err, t('admin.iqTests.saveError')))
  } finally {
    busy.value = false
  }
}
</script>
