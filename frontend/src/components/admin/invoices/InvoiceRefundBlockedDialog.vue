<template>
  <BaseDialog :show="!!block" :title="t('admin.invoices.refundBlock.title')" width="normal" @close="emit('close')">
    <div v-if="block" class="space-y-3" data-testid="invoice-refund-blocked">
      <div class="flex items-start gap-3 rounded-lg border border-amber-200 bg-amber-50 p-3 text-sm text-amber-800 dark:border-amber-900 dark:bg-amber-900/20 dark:text-amber-200">
        <Icon name="exclamationTriangle" size="md" class="mt-0.5 flex-shrink-0" />
        <p>{{ message }}</p>
      </div>
      <dl class="grid grid-cols-2 gap-3 text-sm">
        <div class="min-w-0">
          <dt class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.invoices.fields.application_no') }}</dt>
          <dd class="mt-0.5 break-all font-mono text-gray-900 dark:text-white">{{ block.applicationNo || '—' }}</dd>
        </div>
        <div class="min-w-0">
          <dt class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.invoices.refundBlock.status') }}</dt>
          <dd class="mt-0.5"><InvoiceStatusBadge v-if="block.invoiceStatus" :status="block.invoiceStatus" /></dd>
        </div>
      </dl>
    </div>
    <template #footer>
      <button type="button" class="btn btn-secondary" @click="emit('close')">{{ t('common.close') }}</button>
      <button
        v-if="block?.applicationId"
        type="button"
        class="btn btn-primary"
        data-testid="invoice-refund-blocked-open"
        @click="openApplication"
      >
        {{ t('admin.invoices.refundBlock.open') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import InvoiceStatusBadge from './InvoiceStatusBadge.vue'
import type { InvoiceRefundBlock } from './invoiceErrors'

const props = defineProps<{ block: InvoiceRefundBlock | null }>()
const emit = defineEmits<{ (e: 'close'): void }>()

const { t } = useI18n()
const router = useRouter()

const message = computed(() => {
  const no = props.block?.applicationNo || '—'
  return props.block?.invoiceStatus === 'issued'
    ? t('admin.invoices.refundBlock.issued', { no })
    : t('admin.invoices.refundBlock.active', { no })
})

function openApplication() {
  const id = props.block?.applicationId
  if (!id) return
  emit('close')
  void router.push({ path: '/admin/orders/invoices', query: { application_id: String(id) } })
}
</script>
