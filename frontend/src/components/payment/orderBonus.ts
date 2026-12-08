import type { PaymentOrder } from '@/types/payment'

export function displayRechargeBonus(order: PaymentOrder): number {
  const bonus = order.bonus_amount ?? 0
  const coupon = order.coupon
  if (!coupon) return bonus

  const couponCredit = coupon.credit_bonus_usd ?? (coupon.original_pay_base > 0
    ? order.amount * (coupon.discount_amount / coupon.original_pay_base)
    : 0)
  const extraBonus = Math.round((bonus - couponCredit) * 100) / 100
  return extraBonus > 0.01 ? extraBonus : 0
}
