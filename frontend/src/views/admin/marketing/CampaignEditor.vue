<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { marketing, marketingError, type Campaign } from '@/api/admin/marketing'
import { createInput, devices, languages, validate, type Device, type Language } from './model'
import CanvasPreview from './CanvasPreview.vue'
import CreativeEditor from './CreativeEditor.vue'
import Rules from './Rules.vue'
import Simulation from './Simulation.vue'

const props = defineProps<{ mode: 'create' | 'edit' | 'preview' | 'reuse', source?: Campaign }>()
const emit = defineEmits<{ close: [], saved: [] }>()
const { t, locale } = useI18n()
const existing = props.mode === 'edit' || props.mode === 'preview' ? props.source : undefined
const config = ref(createInput(existing))
if (props.mode === 'reuse') {
  config.value.creative = createInput(props.source).creative
  config.value.name = ''
} else if (!existing && locale.value === 'en') config.value.name = 'Welcome offer'
const tabs = ['design','rules','simulate','preview'] as const
const tab = ref<typeof tabs[number]>(props.mode === 'preview' ? 'preview' : 'design')
const device = ref<Device>(window.innerWidth <= 640 ? 'mobile' : 'desktop')
const lang = ref<Language>(locale.value === 'zh' ? 'zh-CN' : 'en-US')
const selected = ref<string>()
const busy = ref(false)
const uploading = ref(false)
const error = ref('')
const visible = ref(true)
const preview = computed(() => tab.value === 'preview')
const editingLive = existing && ['scheduled','active'].includes(existing.status)
const original = JSON.stringify(config.value)
function close() {
  if (busy.value || uploading.value) return
  if (JSON.stringify(config.value) !== original && !window.confirm(t('marketing.discard'))) return
  emit('close')
}
async function save() {
  if (busy.value || uploading.value || props.mode === 'preview') return
  const issue = validate(config.value, editingLive)
  if (issue) { error.value = t('marketing.' + issue); return }
  if (editingLive && !window.confirm(t('marketing.live'))) return
  busy.value = true
  try {
    await marketing.save(config.value, existing)
    emit('saved')
  } catch (e) { error.value = marketingError(e,t) }
  finally { busy.value = false }
}
</script>

<template>
  <BaseDialog :show="true" :title="t('marketing.' + mode)" width="extra-wide" @close="close">
    <fieldset :disabled="busy || uploading" class="min-w-0 space-y-4 text-sm">
      <nav v-if="mode !== 'preview'" class="flex flex-wrap gap-1 border-b dark:border-dark-600">
        <button v-for="key in tabs" :key="key" class="border-b-2 px-3 py-2 font-medium" :aria-pressed="key === tab"
          :class="key === tab ? 'border-primary-500 text-primary-600 dark:text-primary-300' : 'border-transparent'"
          @click="tab = key; visible = true">{{ t('marketing.' + key) }}</button>
      </nav>
      <div class="grid items-start gap-5" :class="{'lg:grid-cols-2': !preview}">
        <aside class="min-w-0 space-y-3 lg:sticky lg:top-0">
          <div class="flex flex-wrap justify-center gap-2">
            <button v-for="d in devices" :key="d" class="btn btn-sm" :class="device === d ? 'btn-primary' : 'btn-secondary'"
              @click="device = d; visible = true">{{ t('marketing.' + d) }}</button>
            <button v-for="code in languages" :key="code" class="btn btn-sm" :class="lang === code ? 'btn-primary' : 'btn-secondary'"
              @click="lang = code; visible = true">{{ code }}</button>
          </div>
          <CanvasPreview v-if="visible" :key="device + tab + config.creative.animation" v-model:selected="selected"
            :creative="config.creative" :device="device" :lang="lang" :editable="tab === 'design'"
            @close="mode === 'preview' ? close() : visible = false" />
          <button v-else class="btn btn-secondary" @click="visible = true">{{ t('marketing.preview') }}</button>
          <p class="text-center text-xs text-gray-500 dark:text-gray-400">{{ t('marketing.previewHint') }}</p>
        </aside>
        <CreativeEditor v-show="tab === 'design'" v-model="config.creative" v-model:selected="selected" v-model:busy="uploading" :device="device" :lang="lang" />
        <Rules v-show="tab === 'rules'" v-model="config" />
        <Simulation v-if="tab === 'simulate'" :config="config" :id="existing?.id" />
      </div>
    </fieldset>
    <template v-if="mode !== 'preview'" #footer>
      <div class="flex w-full flex-wrap items-center justify-end gap-2">
        <p v-if="error" class="mr-auto text-sm text-red-500" role="alert">{{ error }}</p>
        <button class="btn btn-secondary" @click="close">{{ t('marketing.cancel') }}</button>
        <button class="btn btn-primary" :disabled="busy || uploading" @click="save">{{ t(existing ? 'marketing.save' : 'marketing.saveDraft') }}</button>
      </div>
    </template>
  </BaseDialog>
</template>
