<template>
  <div class="min-w-0 space-y-2">
    <div v-if="svgSource" class="flex flex-wrap items-center gap-2 text-xs">
      <button type="button" class="btn btn-secondary btn-sm" :aria-pressed="showSource" @click="showSource = !showSource">
        {{ t(showSource ? 'admin.iqTests.preview' : 'admin.iqTests.source') }}
      </button>
      <button v-if="!showSource" type="button" class="btn btn-secondary btn-sm" :aria-pressed="checkerboard" @click="checkerboard = !checkerboard">
        {{ t(checkerboard ? 'admin.iqTests.lightCanvas' : 'admin.iqTests.checkerboard') }}
      </button>
    </div>
    <div v-if="svgSource && !showSource" class="iq-canvas flex h-64 items-center justify-center overflow-hidden rounded-lg border border-gray-200 bg-white p-3 dark:border-dark-600" :class="{ 'iq-checkerboard': checkerboard }">
      <img :src="svgSource" :alt="t('admin.iqTests.svgAlt')" class="h-full w-full object-contain" />
    </div>
    <div v-else-if="markdownHtml" class="markdown-body max-h-96 overflow-auto break-words rounded-lg bg-gray-50 p-3 dark:bg-dark-800" v-html="markdownHtml"></div>
    <pre v-else class="max-h-96 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-800">{{ renderedText }}</pre>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import DOMPurify from 'dompurify'
import { marked } from 'marked'
import type { IQRenderMode } from '@/api/admin/iqTests'

const props = defineProps<{
  text?: string
  artifact?: string
  mime?: string
  mode?: IQRenderMode
}>()

const { t } = useI18n()
const showSource = ref(false)
const checkerboard = ref(false)
watch(() => props.artifact, () => { showSource.value = false })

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
  if (svgSource.value) return props.artifact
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
