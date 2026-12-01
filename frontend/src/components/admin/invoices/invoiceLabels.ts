type Translate = (key: string) => string

const PROVIDER_LABEL_KEYS: Record<string, string> = {
  easypay: 'admin.settings.payment.providerEasypay',
  alipay: 'admin.settings.payment.providerAlipay',
  wxpay: 'admin.settings.payment.providerWxpay',
  stripe: 'admin.settings.payment.providerStripe',
  airwallex: 'admin.settings.payment.providerAirwallex'
}

export function invoiceProviderLabel(t: Translate, providerKey: string): string {
  const key = PROVIDER_LABEL_KEYS[providerKey]
  return key ? t(key) : providerKey
}

/** EasyPay custom methods have no locale entry; show their configured code. */
export function invoicePaymentMethodLabel(t: Translate, method: string): string {
  if (!method) return ''
  const key = `payment.methods.${method}`
  const label = t(key)
  return label === key ? method : label
}
