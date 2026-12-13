<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { marketing, type Creative, type Region } from '@/api/admin/marketing'
import { useAppStore } from '@/stores/app'
import { fit, type Device, type Language } from './model'
import PreviewCode from './PreviewCode.vue'
import zh from '@/i18n/locales/zh/marketing'
import en from '@/i18n/locales/en/marketing'

const props = defineProps<{ creative: Creative, device: Device, lang: Language, editable?: boolean }>()
const selected = defineModel<string>('selected')
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const app = useAppStore()
const captions = computed(() => props.lang === 'zh-CN' ? zh : en)
const layout = computed(() => props.creative[props.device])
const canvas = ref<HTMLElement>()
const asset = ref('')
const failed = ref(false)
watch(() => layout.value.asset_id, async (id, _, cleanup) => {
  let stale = false
  asset.value = ''
  failed.value = false
  cleanup(() => {
    stale = true
    if (asset.value) URL.revokeObjectURL(asset.value)
  })
  if (!id) return
  try {
    const blob = await marketing.asset(id)
    if (!stale) {
      if (!/^image\/(png|jpeg|webp)$/i.test(blob.type)) failed.value = true
      else asset.value = URL.createObjectURL(blob)
    }
  } catch { if (!stale) failed.value = true }
}, { immediate: true })

function channelUrl(raw?: string, relative = false) {
  const url = raw?.trim() || ''
  if (/[\\\p{Cc}\u2028\u2029]/u.test(url)) return ''
  if (relative && url.startsWith('/') && !url.includes('//')) return url
  if (!/^https?:\/\/[^/?#]+/i.test(url)) return ''
  try {
    const u = new URL(url)
    return u.username || u.password ? '' : u.href
  } catch { return '' }
}
const group = computed(() => {
  const contact = app.cachedPublicSettings?.community_contact
  if (!contact || !(layout.value.elements.some(e => e.action.type === 'community') ||
    layout.value.image_action?.type === 'community')) return
  const items = contact.items?.length ? contact.items : [{ ...contact, default_for: [], enabled: true, sort_order: 0 }]
  const channels = items.map((item,i) => ({
    sidebar: item.default_for?.some(scene => scene === 'sidebar'), enabled: item.enabled !== false, order: item.sort_order ?? i,
    number: /^[^\p{Cc}\u2028\u2029]{1,64}$/u.test(item.group_number?.trim() || '') ? item.group_number.trim() : '',
    invite: channelUrl(item.invite_url), image: channelUrl(item.qr_image_url, true)
  })).filter(g => g.enabled && (g.number || g.invite || g.image)).sort((a,b) => a.order - b.order)
  return channels.find(g => g.sidebar) ?? channels[0]
})

let drag: { id: number, region: Region, initial: Region, x: number, y: number, resize: boolean } | undefined
function start(event: PointerEvent, region: Region, resize = false) {
  if (!props.editable || !canvas.value || event.button !== 0) return
  selected.value = region.id
  canvas.value.setPointerCapture(event.pointerId)
  drag = { id: event.pointerId, initial: { ...region }, region, x: event.clientX, y: event.clientY, resize }
}
function move(event: PointerEvent) {
  if (!drag || drag.id !== event.pointerId || !canvas.value) return
  const rect = canvas.value.getBoundingClientRect()
  if (!rect.width || !rect.height) return
  const dx = (event.clientX - drag.x) / rect.width
  const dy = (event.clientY - drag.y) / rect.height
  const { region, initial } = drag
  if (drag.resize) {
    const ratio = layout.value.height / layout.value.width
    const square = region.type === 'qr'
    const dw = square && Math.abs(dy * ratio) > Math.abs(dx) ? dy * ratio : dx
    region.w = Math.min(1 - initial.x, square ? (1 - initial.y) * ratio : 1, Math.max(.01, initial.w + dw))
    region.h = Math.min(1 - initial.y, Math.max(.01, initial.h + dy))
  } else {
    region.x = initial.x + dx
    region.y = initial.y + dy
  }
  fit(region, layout.value)
}
const frame = computed(() => {
  const w = Math.max(1,layout.value.width)
  const h = Math.max(1,layout.value.height)
  return { width: 'min(100%, ' + w + 'px, ' + (w / h * 480) + 'px, ' + (w / h * 46) + 'dvh)', aspectRatio: w + '/' + h,
    borderRadius: layout.value.radius / w * 100 + '% / ' + layout.value.radius / h * 100 + '%' }
})
</script>

<template>
  <div class="stage" :style="{backgroundColor:'rgba(15,23,42,' + creative.mask_opacity + ')'}">
    <div :style="frame" class="relative">
      <button type="button" class="group absolute -top-10 right-0 z-10 grid h-10 w-10 place-items-center rounded-full"
        :aria-label="t('marketing.close')" @click="emit('close')">
        <span aria-hidden="true" class="grid h-[26px] w-[26px] place-items-center rounded-full bg-white/80 text-lg leading-none text-gray-900 group-hover:bg-white dark:bg-dark-800/80 dark:text-gray-100 dark:group-hover:bg-dark-800">×</span>
      </button>
      <div ref="canvas" class="surface" :class="[creative.template, device, creative.animation, {editable}]"
        @pointermove="move" @lostpointercapture="drag = undefined" @pointerup="drag = undefined" @pointercancel="drag = undefined">
        <img v-if="asset && !failed" :src="asset" :alt="creative.title[lang]" class="art" draggable="false" @error="failed = true">
        <div v-else-if="failed || !['notice','ticket'].includes(creative.template)" class="art placeholder">
          {{ t(failed ? 'marketing.assetError' : layout.asset_id ? 'marketing.loading' : 'marketing.upload') }}
        </div>
        <div v-if="['ticket','notice','image_text'].includes(creative.template)" class="message">
          <strong>{{ creative.title[lang] }}</strong>
          <p>{{ creative.body[lang] }}</p>
        </div>
        <div v-for="e in layout.elements" :key="e.id" class="region" :class="[e.type, { active: editable && selected === e.id }]"
          :style="{left: e.x * 100 + '%', top: e.y * 100 + '%', width: e.w * 100 + '%', height: e.h * 100 + '%'}"
          :aria-label="e.label?.[lang]" @pointerdown.stop="start($event, e)">
          <PreviewCode v-if="e.type === 'qr'" :action="e.action" :image="group?.image" :invite="group?.invite" />
          <span v-else-if="e.type === 'button' || editable" class="max-h-full overflow-auto">{{ e.label?.[lang] }}</span>
          <span v-if="editable && selected === e.id" class="handle" @pointerdown.stop="start($event, e, true)" />
        </div>
      </div>
    </div>
    <div v-if="creative.template === 'ticket' && (group?.number || (device === 'mobile' && group?.invite))"
      class="mt-2 flex max-w-full items-center gap-2 rounded-full bg-white px-4 py-2 text-xs text-gray-800">
      <span v-if="group?.number" class="truncate">{{ group.number }} · {{ captions.copyNumber }}</span>
      <span v-if="device === 'mobile' && group?.invite">{{ captions.invite }}</span>
    </div>
  </div>
</template>

<style scoped>
.stage { display:grid; grid-template-columns:100%; place-items:center; padding:54px 16px 20px; min-height:min(55dvh,520px); border-radius:8px; }
.surface { container-type:size; position:absolute; inset:0; border-radius:inherit; overflow:hidden; background:white; color:#192637; }
.surface.cutout { background:transparent; }
.art,.message,.stub,.region { position:absolute; overflow-wrap:anywhere; }
.art { inset:0; width:100%; height:100%; object-fit:contain; }
.placeholder { display:grid; place-items:center; background:#e2e8f0; color:#475569; }
.message { inset:12% 9% 26%; overflow:auto; font-size:14px; line-height:1.55; white-space:pre-line; }
.message strong { display:block; margin-bottom:8px; font-size:23px; line-height:1.25; }
.image_text.desktop .art { width:45%; }
.image_text.desktop .message { inset:10% 8% 30% 50%; }
.image_text.mobile .art { height:42%; }
.image_text.mobile .message { inset:45% 6% 25%; }
.ticket { background:linear-gradient(#dcf4ec,white 46%); mask:radial-gradient(circle at 0 72%, transparent 9px, black 10px) left / 51% 100% no-repeat,radial-gradient(circle at 100% 72%, transparent 9px, black 10px) right / 51% 100% no-repeat; }
.ticket::after { content:''; position:absolute; inset:72% 14px auto; border-top:1px dashed #94a3b8; pointer-events:none; }
.ticket .message { inset:5% 6% 71%; text-align:center; }
.region { display:grid; place-items:center; font-size:14px; line-height:1.2; user-select:none; }
@container (height < 350px) {
  .message strong { font-size:17px; margin-bottom:0; }
  .message,.region { font-size:12px; }
}
.region.button { background:#22463e; color:white; border-radius:1.6cqw; font-weight:600; }
.region.qr { background:white; }
.region span { max-width:100%; }
.editable .region { cursor:move; touch-action:none; outline:1px dashed #528af0; }
.editable .region.hotspot { background:#b7d5ffb0; color:#132d64; }
.editable .active { outline:2px solid #2563eb; }
.handle { position:absolute; bottom:0; right:0; width:16px; height:16px; border:2px solid white; background:#2563eb; cursor:nwse-resize; touch-action:none; }
@media (prefers-reduced-motion:no-preference) {
  .fade { animation:appear .24s; }
  .scale { animation:zoom .24s; }
  .slide { animation:slide .24s; }
}
@keyframes appear { from { opacity:0; } }
@keyframes zoom { from { transform:scale(.92); opacity:0; } }
@keyframes slide { from { transform:translateY(24px); opacity:0; } }
</style>
