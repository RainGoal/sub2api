<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { marketing, marketingError, templates, type Creative, type Region, type Template } from '@/api/admin/marketing'
import { addRegion, fit, imageOnly, languages, preset, type Device, type Language } from './model'
import TargetPicker from './TargetPicker.vue'

const creative = defineModel<Creative>({ required: true })
const selected = defineModel<string>('selected')
const busy = defineModel<boolean>('busy')
const props = defineProps<{ device: Device, lang: Language }>()
const { t } = useI18n()
const layout = computed(() => creative.value[props.device])
const current = computed(() => layout.value.elements.find(e => e.id === selected.value))
const error = ref('')
const types = ['button','qr','hotspot'] as const
const fields = ['x','y','w','h'] as const
const sizeFields = ['width','height','radius'] as const
watch(layout, () => { selected.value = undefined; error.value = '' })
function choose(template: Template) {
  if (template === creative.value.template || !window.confirm(t('marketing.replace'))) return
  creative.value = preset(template)
}
function reusePoster() {
  const source = layout.value
  const target = creative.value[props.device === 'desktop' ? 'mobile' : 'desktop']
  if (!source.asset_id || (target.asset_id || target.image_action || target.elements.length) && !window.confirm(t('marketing.replacePoster'))) return
  target.asset_id = source.asset_id
  target.image_action = source.image_action ? { ...source.image_action } : null
  target.height = Math.max(1, Math.round(target.width * source.height / source.width))
  for (const e of target.elements) fit(e, target)
}
function dimension(key: typeof sizeFields[number], value: number) {
  const l = layout.value
  if (!Number.isFinite(value)) return
  l[key] = Math.max(key === 'radius' ? 0 : 1, Math.round(value))
  for (const e of l.elements) fit(e, l)
}
function coordinate(e: Region, key: typeof fields[number], value: number) {
  if (!Number.isFinite(value)) return
  e[key] = Math.max(key === 'w' || key === 'h' ? 0.001 : 0, value / 100)
  fit(e, layout.value)
}
const card = computed(() => creative.value.card)
function ensureCard() {
  return creative.value.card ??= { title: { 'zh-CN': '', 'en-US': '' }, summary: { 'zh-CN': '', 'en-US': '' }, asset_id: null }
}
function setCardText(key: 'title' | 'summary', lang: Language, event: Event) {
  ensureCard()[key][lang] = (event.target as HTMLInputElement).value
}
const thumbnail = ref('')
watch(() => card.value?.asset_id, async (id, _, cleanup) => {
  thumbnail.value = ''
  if (!id) return
  let cancelled = false
  let url = ''
  cleanup(() => {
    cancelled = true
    if (url) URL.revokeObjectURL(url)
  })
  try {
    const asset = await marketing.asset(id)
    if (!cancelled) thumbnail.value = url = URL.createObjectURL(asset)
  } catch {
    if (!cancelled) error.value = t('marketing.assetError')
  }
}, { immediate: true })
async function upload(event: Event, isCard = false) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || busy.value) return
  const l = layout.value
  error.value = ''
  busy.value = true
  try {
    if (!/^image\/(png|webp|jpeg)$/.test(file.type) || !file.size || file.size > 5 * 1024 * 1024) {
      error.value = t('marketing.badAsset')
      return
    }
    const asset = await marketing.upload(file)
    if (isCard) {
      ensureCard().asset_id = asset.id
      return
    }
    l.asset_id = asset.id
    if (imageOnly(creative.value.template)) {
      dimension('height', l.width * asset.height / asset.width)
    }
  } catch (e) { error.value = marketingError(e, t) }
  finally { busy.value = false }
}
</script>
<template>
  <fieldset class="min-w-0 space-y-4" :disabled="busy">
    <div class="grid grid-cols-2 gap-2 sm:grid-cols-3">
      <button v-for="key in templates" :key="key" :aria-pressed="creative.template === key" class="btn"
        :class="creative.template === key ? 'btn-primary' : 'btn-secondary'" @click="choose(key)">{{ t('marketing.' + key) }}</button>
    </div>
    <template v-if="!imageOnly(creative.template)">
      <div v-for="key in (['title','body'] as const)" :key="key" class="grid gap-2 sm:grid-cols-2">
        <label v-for="code in languages" :key="code">{{ t('marketing.' + (key === 'title' ? 'headline' : 'body')) }} · {{ code }}
          <input v-if="key === 'title'" v-model="creative[key][code]" class="input">
          <textarea v-else v-model="creative[key][code]" rows="2" class="input" />
        </label>
      </div>
    </template>
    <div class="grid grid-cols-2 gap-3">
      <label>{{ t('marketing.mask') }} · {{ Math.round(creative.mask_opacity * 100) }}%
        <input v-model.number="creative.mask_opacity" type="range" class="block h-10 w-full" min="0" max="1" step="0.01">
      </label>
      <label>{{ t('marketing.animation') }}
        <select v-model="creative.animation" class="input"><option v-for="key in ['scale','fade','slide','none']" :key="key" :value="key">{{ t('marketing.' + key) }}</option></select>
      </label>
    </div>
    <h4 class="border-t pt-4 font-semibold dark:border-dark-600">{{ t('marketing.' + device) }} · {{ layout.width }} × {{ layout.height }} px</h4>
    <div class="grid grid-cols-3 gap-2">
      <label v-for="key in sizeFields" :key="key">{{ t('marketing.' + key) }}
        <input type="number" class="input" :value="layout[key]" :min="key === 'radius' ? 0 : 1" @change="dimension(key, ($event.target as HTMLInputElement).valueAsNumber)">
      </label>
    </div>
    <div class="flex flex-wrap gap-2">
      <button v-for="ratio in [[1,1],[4,5],[16,9],[9,16]]" :key="ratio.join()" class="btn btn-secondary btn-sm"
        @click="dimension('height', layout.width * ratio[1] / ratio[0])">{{ ratio.join(':') }}</button>
    </div>
    <div v-if="!['ticket','notice'].includes(creative.template)" class="space-y-2">
      <label>{{ t('marketing.asset') }}
        <input type="file" class="mt-1 block w-full" accept="image/png,image/webp,image/jpeg" @change="upload">
      </label>
      <button v-if="layout.asset_id" class="btn btn-secondary" @click="layout.asset_id = null">{{ t('marketing.remove') }} #{{ layout.asset_id }}</button>
    </div>
    <details class="border-t pt-3 dark:border-dark-600" :open="!!card?.asset_id || undefined">
      <summary class="cursor-pointer font-medium">{{ t('marketing.card') }}</summary>
      <p class="mt-2 text-sm text-gray-500 dark:text-gray-400">{{ t('marketing.cardHint') }}</p>
      <div v-for="key in (['title', 'summary'] as const)" :key="key" class="mt-3 grid gap-2 sm:grid-cols-2">
        <label v-for="code in languages" :key="code">{{ t(key === 'title' ? 'marketing.cardTitle' : 'marketing.cardSummary') }} · {{ code }}
          <input class="input" :value="card?.[key][code]" :maxlength="key === 'title' ? 48 : 100" @input="setCardText(key, code, $event)">
        </label>
      </div>
      <label class="mt-3 block">{{ t('marketing.cardImage') }}
        <input type="file" class="mt-1 block w-full" accept="image/png,image/webp,image/jpeg" @change="upload($event, true)">
      </label>
      <div v-if="card?.asset_id" class="mt-2 flex items-center gap-3">
        <img v-if="thumbnail" :src="thumbnail" alt="" class="h-16 w-24 rounded-md object-contain">
        <button class="btn btn-secondary btn-sm" type="button" @click="card.asset_id = null">{{ t('marketing.remove') }} #{{ card.asset_id }}</button>
      </div>
    </details>
    <p v-if="busy">{{ t('marketing.loading') }}</p>
    <p v-if="error" class="text-red-500" role="alert">{{ error }}</p>
    <div>
      {{ t('marketing.imageAction') }}
      <TargetPicker v-model="layout.image_action" optional />
      <button v-if="imageOnly(creative.template) && layout.asset_id" type="button" class="btn btn-secondary btn-sm mt-2" @click="reusePoster">
        {{ t(device === 'desktop' ? 'marketing.applyMobile' : 'marketing.applyDesktop') }}
      </button>
    </div>
    <div class="flex flex-wrap gap-2 border-t pt-3 dark:border-dark-600">
      <button v-for="type in types" :key="type" class="btn btn-secondary btn-sm" @click="selected = addRegion(type,layout)">+ {{ t('marketing.' + type) }}</button>
    </div>
    <div v-if="layout.elements.length" class="flex flex-wrap gap-1">
      <button v-for="(e,i) in layout.elements" :key="e.id" class="btn btn-sm" :class="e.id === selected ? 'btn-primary' : 'btn-secondary'"
        @click="selected = e.id">{{ i + 1 }} · {{ t('marketing.' + e.type) }}</button>
    </div>
    <div v-if="current" class="space-y-3">
      <div class="grid grid-cols-2 gap-2 sm:grid-cols-4">
        <label v-for="key in fields" :key="key">{{ key.toUpperCase() }} %
          <input type="number" min="0" max="100" step="0.1" class="input" :disabled="current.type === 'qr' && key === 'h'"
            :value="+(current[key] * 100).toFixed(3)" @change="coordinate(current,key,($event.target as HTMLInputElement).valueAsNumber)">
        </label>
      </div>
      <div v-if="current.label" class="grid gap-2 sm:grid-cols-2">
        <label v-for="code in languages" :key="code">{{ t('marketing.label') }} · {{ code }}<input v-model="current.label[code]" class="input"></label>
      </div>
      <TargetPicker v-model="current.action" />
      <button class="btn btn-danger btn-sm" @click="layout.elements.splice(layout.elements.indexOf(current),1)">{{ t('marketing.remove') }} · {{ current.label?.[lang] || current.id }}</button>
    </div>
  </fieldset>
</template>
