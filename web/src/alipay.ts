// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import type { Model, Order } from './api/client'

export type CheckoutMethod = Model['CheckoutMethod']
export type ScanPayment = {qrCode: string; expiresAt: number}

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
  if (!value.startsWith(gateway + '?') || /[#\s\p{Cc}]/u.test(value) || value.length <= gateway.length + 1) {
    throw new Error('支付宝沙箱地址异常，已阻止跳转。')
  }
  return value
}

// Accept the old URL-only response exclusively for desktop checkout.
// A QR payload is opaque data for the local renderer, never a link to open.
export function sandboxDestination(method: CheckoutMethod, result: Partial<Model['Checkout']>, payBefore: string, now: number) {
  const invalid = new Error('支付宝沙箱支付信息异常，请重新打开订单。')
  if (result.method !== method && !(result.method === undefined && method === 'desktop')) throw invalid
  const {qrCode, expiresAt} = result
  const expiry = expiresAt === undefined && method !== 'qr' ? payBefore : expiresAt
  if (typeof expiry !== 'string') throw invalid
  const deadline = Math.min(Date.parse(expiry), Date.parse(payBefore))
  if (!Number.isFinite(deadline)) throw invalid
  if (deadline <= now) throw new Error(method === 'qr' ? '二维码已过期，请重新发起扫码支付。' : '支付链接已过期，请重新打开订单。')
  if (method !== 'qr') {
    if (typeof result.url !== 'string' || qrCode !== undefined) throw invalid
    return sandboxURL(result.url)
  }
  // Bound the UTF-8 byte length for a single QR symbol at level M.
  if (result.url !== undefined || typeof qrCode !== 'string' || !qrCode || /[\s\p{Cc}\p{Cs}]/u.test(qrCode) ||
    new TextEncoder().encode(qrCode).length > 2048) throw invalid
  return {qrCode, expiresAt: deadline}
}

// Return parameters only identify which order to fetch. Payment status always
// comes from the authenticated API, even if the browser was redirected.
export function alipayReturn(search: URLSearchParams) {
  if (search.get('alipay') !== 'return' || search.getAll('alipay').length !== 1) return
  const ids = search.getAll('order')
  if (ids.length === 1 && /^[a-zA-Z0-9_-]{1,64}$/.test(ids[0])) return ids[0]
}
