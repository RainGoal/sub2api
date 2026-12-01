<template>
  <span class="badge whitespace-nowrap" :class="badgeClass" :data-status="status">{{ label }}</span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { INVOICE_STATUS_BADGE } from '@/utils/invoice'
import type { InvoiceApplicationStatus } from '@/api/admin/invoices'

const props = defineProps<{ status: InvoiceApplicationStatus | string }>()
const { t } = useI18n()

const known = computed(() => props.status in INVOICE_STATUS_BADGE)
const badgeClass = computed(() => INVOICE_STATUS_BADGE[props.status as InvoiceApplicationStatus] ?? 'badge-gray')
const label = computed(() => (known.value ? t(`admin.invoices.status.${props.status}`) : props.status))
</script>
