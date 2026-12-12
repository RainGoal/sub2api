<template>
  <div class="space-y-2 text-sm">
    <label class="block">
      <span class="input-label">{{ t(inherit ? 'admin.iqTests.overrideEmails' : 'admin.iqTests.defaultEmails') }}</span>
      <input ref="emailField" type="email" multiple class="input" :value="rawEmails" :disabled="sending"
        :placeholder="t('admin.iqTests.emailHint')" @input="update" />
    </label>
    <p class="break-all">{{ t('admin.iqTests.effectiveEmails', { emails: recipients.join(', ') || '–' }) }}</p>
    <p :class="smtp ? 'text-emerald-700 dark:text-emerald-300' : 'text-amber-700 dark:text-amber-300'">
      {{ t(smtp ? 'admin.iqTests.smtpReady' : 'admin.iqTests.smtpMissing') }}
    </p>
    <p v-if="!recipients.length" class="text-amber-700 dark:text-amber-300">{{ t('admin.iqTests.emailMissing') }}</p>
    <div class="flex flex-wrap gap-2">
      <select v-model="event" class="input w-auto" :aria-label="t('admin.iqTests.notifyEvent')" :disabled="sending">
        <option value="quarantined">{{ t('admin.iqTests.notifyStop') }}</option>
        <option value="released">{{ t('admin.iqTests.notifyRelease') }}</option>
      </select>
      <button type="button" class="btn btn-secondary btn-sm" :disabled="!smtp || !recipients.length || sending" @click="test">
        {{ t(sending ? 'common.loading' : 'admin.iqTests.testEmail') }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { iqTestsAPI } from '@/api/admin/iqTests'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'

const props = defineProps<{ modelValue?: string[]; inherit?: string[]; smtp?: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: string[]] }>()
const { t } = useI18n()
const app = useAppStore()
const event = ref<'quarantined' | 'released'>('quarantined')
const rawEmails = ref(props.modelValue?.join(', ') ?? '')
const emailField = ref<HTMLInputElement>()
const sending = ref(false)
const recipients = computed(() => props.modelValue?.length ? props.modelValue : props.inherit ?? [])

function update(e: Event) {
  const input = e.target as HTMLInputElement
  rawEmails.value = input.value
  emit('update:modelValue', [...new Set(input.value.split(',').map(email => email.trim()).filter(Boolean))])
}

async function test() {
  if (sending.value || !props.smtp || !recipients.value.length) return
  if (!emailField.value?.reportValidity()) return
  sending.value = true
  try {
    await iqTestsAPI.testNotification(recipients.value, event.value)
    app.showSuccess(t('admin.iqTests.emailAccepted'))
  } catch (err) {
    app.showError(extractApiErrorMessage(err, t('admin.iqTests.emailError')))
  } finally {
    sending.value = false
  }
}
</script>
