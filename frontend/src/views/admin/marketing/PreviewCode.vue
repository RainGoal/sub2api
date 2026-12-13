<script setup lang="ts">
import { ref, watch } from 'vue'
import QRCode from 'qrcode'
import type { Target } from '@/api/admin/marketing'
import { safeTarget } from './model'

const props = defineProps<{ action: Target, image?: string, invite?: string }>()
const source = ref('')
watch(props, async (_, __, cleanup) => {
  source.value = ''
  const action = props.action
  if (!safeTarget(action)) return
  let stale = false
  cleanup(() => { stale = true })
  if (action.type === 'community' && props.image) {
    const img = new Image()
    img.referrerPolicy = 'no-referrer'
    img.src = props.image
    try {
      await img.decode()
      if (!stale) source.value = props.image
      return
    } catch { /* Fall back to the current invitation. */ }
  }
  const url = action.type === 'community' ? props.invite
    : action.type === 'external' ? action.url : ''
  if (url && !stale) {
    const code = await QRCode.toDataURL(url, { width: 360, margin: 2 }).catch(() => '')
    if (!stale) source.value = code
  }
}, { immediate: true, deep: true })
</script>
<template>
  <img v-if="source" :src="source" alt="QR" referrerpolicy="no-referrer" class="h-full w-full object-contain" draggable="false">
  <span v-else class="grid h-full w-full place-items-center border border-dashed border-gray-400 bg-white text-sm text-gray-500">QR</span>
</template>
