<template>
  <DataTable :columns="columns" :data="orders" :loading="loading">
    <template #cell-id="{ value }">
      <span class="font-mono text-sm">#{{ value }}</span>
    </template>
    <template #cell-out_trade_no="{ value }">
      <span class="text-sm text-gray-900 dark:text-white">{{ value }}</span>
    </template>
    <template v-if="showUser" #cell-user_email="{ value, row }">
      <div class="text-sm">
        <span class="text-gray-900 dark:text-white">{{ value || row.user_name || '#' + row.user_id }}</span>
        <span v-if="row.user_notes" class="ml-1 text-xs text-gray-400">({{ row.user_notes }})</span>
      </div>
    </template>
    <template #cell-pay_amount="{ value, row }">
      <div class="text-sm">
        <div :class="row.coupon && 'flex flex-wrap items-center gap-x-1.5 gap-y-0.5 leading-5'">
          <span class="text-gray-900 dark:text-white" :class="row.coupon ? 'font-semibold' : 'font-medium'">{{ paymentAmountSymbol(row) }}{{ value.toFixed(2) }}</span>
          <s v-if="row.coupon && row.coupon.original_pay_base > row.pay_amount" class="text-xs text-gray-500 dark:text-gray-400">
            {{ couponAmount(row.coupon.original_pay_base, row.coupon.currency) }}
          </s>
          <span v-if="row.fee_rate > 0" class="text-xs text-gray-400" :class="!row.coupon && 'ml-1'" :title="t('payment.orders.fee') + ': ' + row.fee_rate + '%'">
            ({{ t('payment.orders.fee') }} {{ row.fee_rate }}%)
          </span>
          <component
            :is="openCouponDetails ? 'button' : 'span'"
            v-if="row.coupon"
            :type="openCouponDetails ? 'button' : undefined"
            class="inline-flex h-5 max-w-40 items-center gap-1 rounded-full px-1.5 text-xs font-medium sm:max-w-48"
            :class="[
              row.coupon.status === 'consumed' ? 'badge-success' : 'badge-gray',
              openCouponDetails && 'hover:underline focus-visible:outline focus-visible:outline-1 focus-visible:outline-offset-1'
            ]"
            :title="couponTitle(row.coupon)"
            @click.stop="openCouponDetails?.(row)"
          >
            <Icon name="ticket" size="xs" class="shrink-0" aria-hidden="true" />
            <span class="truncate">{{ row.coupon.coupon_name }}</span>
            <span class="shrink-0 tabular-nums">· {{ couponAmount(-row.coupon.discount_amount, row.coupon.currency) }}</span>
          </component>
        </div>
        <div v-if="row.coupon || row.amount !== row.pay_amount || (row.bonus_amount ?? 0) > 0" class="text-xs text-gray-500" :class="row.coupon && 'dark:text-gray-400'">
          {{ t('payment.orders.creditedAmount') }}: {{ creditedAmountSymbol }}{{ row.amount.toFixed(2) }}
          <span v-if="displayRechargeBonus(row) > 0" class="ml-1 text-amber-600 dark:text-amber-400">
            ({{ t('payment.orders.bonusIncluded', { amount: creditedAmountSymbol + displayRechargeBonus(row).toFixed(2) }) }})
          </span>
        </div>
      </div>
    </template>
    <template #cell-payment_type="{ value }">
      <span class="text-sm text-gray-700 dark:text-gray-300">{{ t('payment.methods.' + value, value) }}</span>
    </template>
    <template #cell-status="{ value }">
      <OrderStatusBadge :status="value" />
    </template>
    <template #cell-created_at="{ value }">
      <span class="text-xs text-gray-500 dark:text-gray-400">{{ formatDate(value) }}</span>
    </template>
    <template #cell-actions="{ row }">
      <slot name="actions" :row="row" />
    </template>
  </DataTable>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { OrderCouponSummary, PaymentOrder } from '@/types/payment'
import type { Column } from '@/components/common/types'
import DataTable from '@/components/common/DataTable.vue'
import Icon from '@/components/icons/Icon.vue'
import OrderStatusBadge from '@/components/payment/OrderStatusBadge.vue'
import { currencySymbol, formatPaymentAmount } from '@/components/payment/currency'
import { displayRechargeBonus } from '@/components/payment/orderBonus'

const { t, locale } = useI18n()

const props = defineProps<{
  orders: PaymentOrder[]
  loading: boolean
  showUser?: boolean
  openCouponDetails?: (order: PaymentOrder) => void
}>()

function formatDate(dateStr: string) { return new Date(dateStr).toLocaleString() }

const creditedAmountSymbol = currencySymbol('USD')
const couponAmount = (amount: number, currency: string) => formatPaymentAmount(amount, currency, locale?.value)

function couponTitle(coupon: OrderCouponSummary): string {
  const lines = [
    coupon.coupon_name,
    t('admin.coupons.orders.original', { amount: couponAmount(coupon.original_pay_base, coupon.currency) }),
    t('admin.coupons.orders.discount', { amount: couponAmount(coupon.discount_amount, coupon.currency) }),
    t(`admin.coupons.orders.status.${coupon.status}`)
  ]
  if (coupon.grant_note) lines.push(`${t('admin.coupons.orders.grantNote')}: ${coupon.grant_note}`)
  return lines.join('\n')
}

function paymentAmountSymbol(order: PaymentOrder): string {
  return currencySymbol(order.currency)
}

const columns = computed((): Column[] => {
  const cols: Column[] = [
    { key: 'id', label: t('payment.orders.orderId') },
    { key: 'out_trade_no', label: t('payment.orders.orderNo') },
  ]
  if (props.showUser) {
    cols.push({ key: 'user_email', label: t('payment.admin.colUser') })
  }
  cols.push(
    { key: 'pay_amount', label: t('payment.orders.payAmount') },
    { key: 'payment_type', label: t('payment.orders.paymentMethod') },
    { key: 'status', label: t('payment.orders.status') },
    { key: 'created_at', label: t('payment.orders.createdAt') },
    { key: 'actions', label: t('common.actions') },
  )
  return cols
})
</script>
