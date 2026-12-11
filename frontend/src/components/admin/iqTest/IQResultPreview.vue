<template>
  <div class="min-w-0 space-y-2">
    <div v-if="svgSource || htmlSrcdoc" class="flex flex-wrap items-center gap-2 text-xs">
      <button type="button" class="btn btn-secondary btn-sm" :aria-pressed="showSource" @click="showSource = !showSource">
        {{ t(showSource ? 'admin.iqTests.preview' : 'admin.iqTests.source') }}
      </button>
      <button v-if="!showSource" type="button" class="btn btn-secondary btn-sm" :aria-pressed="checkerboard" @click="checkerboard = !checkerboard">
        {{ t(checkerboard ? 'admin.iqTests.lightCanvas' : 'admin.iqTests.checkerboard') }}
      </button>
      <button v-if="htmlSrcdoc && !showSource" type="button" class="btn btn-secondary btn-sm" @click="expanded = true">
        {{ t('admin.iqTests.expandPreview') }}
      </button>
      <button v-if="htmlSrcdoc" type="button" class="btn btn-secondary btn-sm" @click="downloadHTML">
        <Icon name="download" size="sm" />
        {{ t('admin.iqTests.downloadHTML') }}
      </button>
    </div>
    <div v-if="svgSource && !showSource" class="iq-canvas flex aspect-[16/10] min-h-[260px] max-h-[440px] w-full items-center justify-center overflow-hidden rounded-lg border border-gray-200 bg-white p-3 dark:border-dark-600" :class="{ 'iq-checkerboard': checkerboard }">
      <img :src="svgSource" :alt="t('admin.iqTests.svgAlt')" class="h-full w-full object-contain" />
    </div>
    <iframe
      v-else-if="htmlSrcdoc && !showSource"
      :srcdoc="htmlSrcdoc"
      :title="t('admin.iqTests.htmlPreview')"
      sandbox=""
      referrerpolicy="no-referrer"
      loading="lazy"
      class="iq-canvas block aspect-[16/10] min-h-[260px] max-h-[440px] w-full rounded-lg border border-gray-200 bg-white dark:border-dark-600"
      :class="{ 'iq-checkerboard': checkerboard }"
    />
    <div v-else-if="!showSource && markdownHtml" class="markdown-body max-h-96 overflow-auto break-words rounded-lg bg-gray-50 p-3 dark:bg-dark-800" v-html="markdownHtml"></div>
    <pre v-else class="max-h-96 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-800">{{ renderedText }}</pre>
    <BaseDialog v-if="htmlSrcdoc" :show="expanded" :title="t('admin.iqTests.htmlPreview')" width="full" @close="expanded = false">
      <iframe
        v-if="expanded"
        :srcdoc="htmlSrcdoc"
        :title="t('admin.iqTests.htmlPreview')"
        sandbox=""
        referrerpolicy="no-referrer"
        loading="lazy"
        class="iq-canvas block h-[70dvh] w-full rounded-lg border border-gray-200 bg-white dark:border-dark-600"
        :class="{ 'iq-checkerboard': checkerboard }"
      />
    </BaseDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import DOMPurify from 'dompurify'
import { saveAs } from 'file-saver'
import { marked } from 'marked'
import type { IQRenderMode } from '@/api/admin/iqTests'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{
  text?: string
  artifact?: string
  mime?: string
  mode?: IQRenderMode
}>()

const { t } = useI18n()
const showSource = ref(false)
const checkerboard = ref(false)
const expanded = ref(false)

const htmlSrcdoc = computed(() => {
  if (props.mime !== 'text/html' || !props.artifact) return ''
  return new TextEncoder().encode(props.artifact).length <= 256 * 1024 ? props.artifact : ''
})
watch([() => props.artifact, () => props.mime], () => {
  showSource.value = false
  expanded.value = false
})

function downloadHTML() {
  if (htmlSrcdoc.value) saveAs(new Blob([htmlSrcdoc.value], { type: 'text/html;charset=utf-8' }), 'iq-test-result.html')
}

const svgSource = computed(() => {
  if (props.mime !== 'image/svg+xml' || !props.artifact) return ''
  const bytes = new TextEncoder().encode(props.artifact)
  if (bytes.length > 128 * 1024) return ''
  let binary = ''
  for (const byte of bytes) binary += String.fromCharCode(byte)
  return 'data:image/svg+xml;base64,' + btoa(binary)
})
const markdownHtml = computed(() => {
  if (props.mode !== 'markdown' || !props.text) return ''
  return DOMPurify.sanitize(marked.parse(props.text, { async: false }), {
    ALLOWED_TAGS: ['p', 'br', 'hr', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'pre', 'code', 'blockquote', 'strong', 'em', 'del', 'ol', 'ul', 'li', 'table', 'thead', 'tbody', 'tr', 'th', 'td'],
    ALLOWED_ATTR: [],
    ALLOW_DATA_ATTR: false,
    ALLOW_ARIA_ATTR: false
  })
})
const renderedText = computed(() => {
  if (svgSource.value || htmlSrcdoc.value) return props.artifact
  if (props.mode === 'json' && props.text) {
    try {
      return JSON.stringify(JSON.parse(props.artifact || props.text), null, 2)
    } catch {
      return props.text
    }
  }
  return props.text || t('admin.iqTests.noOutput')
})
</script>

<style scoped>
.iq-checkerboard {
  background-color: #fff;
  background-image: repeating-conic-gradient(#e5e7eb 0% 25%, transparent 0% 50%);
  background-size: 20px 20px;
}
</style>
