<template>
  <IQTestRunner v-if="account" :show="show" :target="{ id: account.id, name: account.name, type: 'account' }" @close="emit('close')" />
</template>
<script setup lang="ts">
import IQTestRunner from '@/components/admin/iqTest/IQTestRunner.vue'
import type { Account } from '@/types'
defineProps<{ show: boolean; account: Account | null }>()
const emit = defineEmits<{ close: [] }>()
</script>
