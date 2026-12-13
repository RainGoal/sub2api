<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { marketing, marketingError, type Resolution } from '@/api/admin/marketing'

const props = defineProps<{ existing?: number[], disabled?: boolean }>()
const emit = defineEmits<{ add: [ids: number[]] }>()
const { t } = useI18n()
const raw = ref('')
const busy = ref(false)
const error = ref('')
const result = ref<Resolution>()
const identifiers = computed(() => raw.value.split(/[\s,;，；]+/).filter(Boolean))
const matched = computed(() => result.value?.users.filter(u => !props.existing?.includes(u.id)) ?? [])
const repeats = computed(() => identifiers.value.length - matched.value.length - (result.value?.errors.length ?? 0))
watch(raw, () => { result.value = undefined; error.value = '' })
async function readFile(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  busy.value = true
  try {
    const bytes = await file.arrayBuffer()
    try { raw.value = new TextDecoder('utf-8', { fatal: true }).decode(bytes) }
    catch { raw.value = new TextDecoder('gbk').decode(bytes) }
  } catch { error.value = t('marketing.invalid') }
  finally { busy.value = false }
}
async function resolve() {
  if (busy.value || !identifiers.value.length) return
  busy.value = true
  error.value = ''
  try { result.value = await marketing.resolve(identifiers.value) }
  catch (e) { error.value = marketingError(e, t) }
  finally { busy.value = false }
}
function confirm() {
  emit('add', matched.value.map(u => u.id))
  raw.value = ''
}
</script>

<template>
  <fieldset class="min-w-0 space-y-2" :disabled="busy || disabled">
    <textarea v-model="raw" class="input" rows="2" :placeholder="t('marketing.identifiers')" :aria-label="t('marketing.identifiers')" />
    <div class="flex flex-wrap items-center gap-2">
      <input type="file" accept=".txt,.csv" class="min-w-0 flex-1 text-xs" :aria-label="t('marketing.file')" @change="readFile">
      <button class="btn btn-secondary" :disabled="!identifiers.length" @click="resolve">{{ t('marketing.resolve') }}</button>
    </div>
    <p v-if="error" role="alert" class="text-red-500">{{ error }}</p>
    <div v-if="result" class="space-y-2">
      <div class="max-h-36 overflow-auto break-all text-sm">
        <p v-for="user in matched" :key="user.id">#{{ user.id }} · {{ user.email }}</p>
        <p v-for="(item,i) in result.errors" :key="i" class="text-red-500">{{ item.identifier }} · {{ t('marketing.' + item.reason) }}</p>
      </div>
      <p>{{ t('marketing.duplicates', { count: repeats }) }}</p>
      <button class="btn btn-primary" :disabled="!matched.length" @click="confirm">{{ t('marketing.add', { count: matched.length }) }}</button>
    </div>
  </fieldset>
</template>
