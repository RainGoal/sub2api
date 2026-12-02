<template>
  <span
    class="inline-flex shrink-0 items-center rounded px-1.5 py-0.5 text-[11px] font-medium leading-4"
    :class="expired ? 'bg-gray-100 text-gray-500 opacity-60 dark:bg-dark-700 dark:text-gray-400' : groupBadgeToneClasses[badge.tone] || groupBadgeToneClasses.neutral"
    :title="expired ? t('admin.groups.badges.expired') : undefined"
  >
    <span :class="{ 'line-through': expired }">{{ badge.text || t('admin.groups.badges.preview') }}</span>
    <span v-if="expired" class="ml-1">{{ t('admin.groups.badges.expired') }}</span>
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { GroupBadge } from '@/types'
import { groupBadgeToneClasses, isGroupBadgeExpired } from './groupBadges'

const props = defineProps<{ badge: GroupBadge }>()
const { t } = useI18n()
const expired = computed(() => isGroupBadgeExpired(props.badge))
</script>
