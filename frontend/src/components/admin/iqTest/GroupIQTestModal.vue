<template>
  <IQTestRunner v-if="group" :show="show" :target="{ id: group.id, name: group.name, type: 'group', platform: group.platform }"
    group-modes @close="emit('close')" />
</template>
<script setup lang="ts">
import IQTestRunner from './IQTestRunner.vue'
import type { AdminGroup } from '@/types'
defineProps<{ show: boolean; group: AdminGroup | null }>()
const emit = defineEmits<{ close: [] }>()
</script>
