// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import type { Order } from './api/client'

export function sandboxAmount(currency: string, minor: string) {
  return currency === 'CNY' && /^[1-9]\d{0,10}$/.test(minor) && Number(minor) <= 10_000_000_000
}

type Payable = Pick<Order, 'status' | 'currency' | 'amountMinor' | 'payBefore' | 'legacyPayment' | 'gifted' |
  'xuiDelivery' | 'alipayAttempt' | 'reviewPending' | 'reviewReturned'>

export function sandboxActions(order: Payable | undefined, enabled = false, now: number) {
  if (!order || order.gifted || order.legacyPayment || order.xuiDelivery || order.reviewPending > 0 ||
    order.reviewReturned > 0 || !sandboxAmount(order.currency, order.amountMinor)) return {}
  if (order.status === 'expired' || order.status === 'cancelled') return {check: !!order.alipayAttempt}
  if (order.status !== 'pending') return {}
  const remaining = Date.parse(order.payBefore) - now
  return {
    checkout: enabled && remaining >= 60_000,
    check: !!order.alipayAttempt,
    closing: enabled && remaining < 60_000,
  }
}

export function sandboxURL(value: string) {
  const gateway = 'https://openapi-sandbox.dl.alipaydev.com/gateway.do'
  if (!value.startsWith(gateway + '?') || value.includes('#') || value.length <= gateway.length + 1) {
    throw new Error('支付宝沙箱地址异常，已阻止跳转。')
  }
  return value
}

// Return parameters only identify which order to fetch. Payment status always
// comes from the authenticated API, even if the browser was redirected.
export function alipayReturn(search: URLSearchParams) {
  if (search.get('alipay') !== 'return' || search.getAll('alipay').length !== 1) return
  const ids = search.getAll('order')
  if (ids.length === 1 && /^[a-zA-Z0-9_-]{1,64}$/.test(ids[0])) return ids[0]
}
