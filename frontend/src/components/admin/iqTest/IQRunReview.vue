<template>
  <form class="space-y-3 border-t border-gray-200 pt-3 dark:border-dark-700" @submit.prevent="save">
    <div class="grid gap-3 sm:grid-cols-[minmax(8rem,1fr)_2fr]">
      <label class="space-y-1 text-sm">
        <span class="input-label">{{ t('admin.iqTests.verdict') }}</span>
        <select v-model="review.admin_verdict" class="input" :disabled="saving">
          <option value="">{{ t('admin.iqTests.unreviewed') }}</option>
          <option v-for="value in verdicts" :key="value" :value="value">{{ t('admin.iqTests.verdicts.' + value) }}</option>
        </select>
      </label>
      <label class="space-y-1 text-sm">
        <span class="input-label">{{ t('admin.iqTests.adminNote') }}</span>
        <textarea v-model="review.admin_note" class="input" rows="2" maxlength="4000" :disabled="saving"></textarea>
      </label>
    </div>
    <div class="flex flex-wrap items-center justify-between gap-2">
      <label class="flex items-center gap-2 text-sm">
        <input v-model="review.is_public" type="checkbox" :disabled="saving || (!canPublish && !review.is_public)" />
        <span>{{ t('admin.iqTests.publicRun') }}</span>
      </label>
      <button type="submit" class="btn btn-primary btn-sm" :disabled="saving || !dirty">{{ t('common.save') }}</button>
    </div>
    <p v-if="!canPublish" class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.iqTests.publicEligibility') }}</p>
    <p v-if="error" class="text-sm text-red-700 dark:text-red-400" role="alert">{{ error }}</p>
  </form>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { iqTestsAPI, verdicts, type IQReview, type IQRun } from '@/api/admin/iqTests'
import { extractApiErrorMessage } from '@/utils/apiError'

const props = defineProps<{ run: IQRun; promptAllowsPublic?: boolean }>()
const emit = defineEmits<{ saved: [IQRun] }>()
const { t } = useI18n()
const fromRun = (): IQReview => ({
  admin_verdict: props.run.admin_verdict || '',
  admin_note: props.run.admin_note || '',
  is_public: props.run.is_public
})
const review = reactive(fromRun())
const saving = ref(false)
const error = ref('')
const canPublish = computed(() => props.run.target_type === 'group' && props.run.status === 'success' &&
  Boolean(props.run.prompt_id) && (props.promptAllowsPublic ?? props.run.prompt_snapshot?.allow_public) === true)
watch(() => props.run, () => {
  Object.assign(review, fromRun())
  error.value = ''
})
const dirty = computed(() => JSON.stringify(review) !== JSON.stringify(fromRun()))
async function save() {
  if (saving.value || !dirty.value) return
  saving.value = true
  error.value = ''
  try {
    emit('saved', await iqTestsAPI.reviewRun(props.run.id, { ...review }))
  } catch (err) {
    error.value = extractApiErrorMessage(err, t('admin.iqTests.saveError'))
  } finally {
    saving.value = false
  }
}
</script>
