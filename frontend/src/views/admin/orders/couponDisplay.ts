import type { CouponTemplateInput } from '@/api/admin/coupons'
import { formatPaymentAmount } from '@/components/payment/currency'
import { extractI18nErrorMessage } from '@/utils/apiError'

type Translate = (key: string, params?: Record<string, unknown>) => string

export function formatCouponDiscount(
  coupon: Pick<CouponTemplateInput, 'discount_type' | 'discount_value' | 'currency'>,
  t: Translate,
  locale: string
): string {
  if (coupon.discount_type === 'fixed_amount') {
    return t('admin.coupons.fixedDiscount', {
      amount: formatPaymentAmount(coupon.discount_value, coupon.currency, locale)
    })
  }
  const number = new Intl.NumberFormat(locale, { maximumFractionDigits: 4 })
  return t('admin.coupons.percentDiscount', {
    rate: number.format((100 - coupon.discount_value) / 10),
    payPercent: number.format(100 - coupon.discount_value),
    discount: number.format(coupon.discount_value)
  })
}

export function isCouponForbidden(err: unknown): boolean {
  const error = err as { status?: number; response?: { status?: number } } | null
  return error?.status === 403 || error?.response?.status === 403
}

export function couponErrorMessage(err: unknown, t: Translate, fallback: string): string {
  return isCouponForbidden(err)
    ? t('admin.coupons.forbidden')
    : extractI18nErrorMessage(err, t, 'admin.coupons.errors', fallback)
}
