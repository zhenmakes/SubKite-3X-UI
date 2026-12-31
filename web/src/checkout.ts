// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import type { Model, Order, SiteSettings } from './api/client'

export type CheckoutMethod = Model['CheckoutMethod']
export type Gateway = 'alipay' | 'stripe'
export type ScanPayment = {qrCode: string; expiresAt: number}
type Channels = Pick<SiteSettings, 'alipaySandbox' | 'stripeSandbox'>

function sandboxAmount(currency: string, minor: string) {
  return currency === 'CNY' && /^[1-9]\d{0,10}$/.test(minor) && Number(minor) <= 10_000_000_000
}

export function sandboxName(site: Channels | undefined, currency?: string, minor?: string) {
  if (minor !== undefined && (!currency || !sandboxAmount(currency, minor))) return ''
  const stripe = site?.stripeSandbox && (minor === undefined || minor.length <= 8)
  if (site?.alipaySandbox) return stripe ? '支付宝或 Stripe 沙箱' : '支付宝沙箱'
  return stripe ? 'Stripe 沙箱' : ''
}

type Payable = Pick<Order, 'status' | 'currency' | 'amountMinor' | 'payBefore' | 'legacyPayment' | 'gifted' |
  'xuiDelivery' | 'alipayAttempt' | 'stripeAttempt' | 'reviewPending' | 'reviewReturned'>

export function sandboxActions(order: Payable | undefined, site: Channels | undefined, now: number) {
  if (!order || order.gifted || order.legacyPayment || order.xuiDelivery || order.reviewPending > 0 ||
    order.reviewReturned > 0 || !sandboxAmount(order.currency, order.amountMinor) || (order.alipayAttempt && order.stripeAttempt)) return {}
  const check = !!(order.alipayAttempt || order.stripeAttempt)
  if (order.status === 'expired' || order.status === 'cancelled') return {check}
  if (order.status !== 'pending') return {}
  const remaining = Date.parse(order.payBefore) - now
  const alipay = !!site?.alipaySandbox && !order.stripeAttempt
  const stripe = !!site?.stripeSandbox && !order.alipayAttempt && order.amountMinor.length <= 8
  const stripeReady = order.stripeAttempt ? remaining > 0 : remaining >= 31 * 60_000
  return {
    checkout: alipay && remaining >= 60_000,
    stripe: stripe && stripeReady,
    check,
    closing: alipay && remaining < 60_000,
    stripeClosing: stripe && !stripeReady,
  }
}

export function sandboxURL(value: string) {
  const gateway = 'https://openapi-sandbox.dl.alipaydev.com/gateway.do'
  if (!value.startsWith(gateway + '?') || /[#\s\p{Cc}]/u.test(value) || value.length <= gateway.length + 1) {
    throw new Error('支付宝沙箱地址异常，已阻止跳转。')
  }
  return value
}

function stripeURL(value: string) {
  // Checkout appends a fragment. Preserve it and never surface the URL in errors.
  if (!value.startsWith('https://checkout.stripe.com/') || /[\s\\\p{Cc}]/u.test(value) ||
    value.includes('cs_live_') || new URL(value).pathname === '/') {
    throw new Error('Stripe 收银台地址异常，已阻止跳转。')
  }
  return value
}

// Accept the old URL-only response exclusively for desktop checkout.
// A QR payload is opaque data for the local renderer, never a link to open.
export function sandboxDestination(method: CheckoutMethod, result: Partial<Model['Checkout']>, payBefore: string, now: number) {
  const invalid = new Error('沙箱支付信息异常，请重新打开订单。')
  if (result.method !== method && !(result.method === undefined && method === 'desktop')) throw invalid
  const {qrCode, expiresAt} = result
  const expiry = expiresAt === undefined && (method === 'desktop' || method === 'wap') ? payBefore : expiresAt
  if (typeof expiry !== 'string') throw invalid
  const deadline = Math.min(Date.parse(expiry), Date.parse(payBefore))
  if (!Number.isFinite(deadline)) throw invalid
  if (deadline <= now) throw new Error(method === 'qr' ? '二维码已过期，请重新发起扫码支付。' : '支付链接已过期，请重新打开订单。')
  if (method !== 'qr') {
    if (typeof result.url !== 'string' || qrCode !== undefined) throw invalid
    return method === 'stripe' ? stripeURL(result.url) : sandboxURL(result.url)
  }
  // Bound the UTF-8 byte length for a single QR symbol at level M.
  if (result.url !== undefined || typeof qrCode !== 'string' || !qrCode || /[\s\p{Cc}\p{Cs}]/u.test(qrCode) ||
    new TextEncoder().encode(qrCode).length > 2048) throw invalid
  return {qrCode, expiresAt: deadline}
}

// Return parameters only identify which order to fetch. Payment status always
// comes from the authenticated API, even if the browser was redirected.
export function checkoutReturn(search: URLSearchParams) {
  if (search.has('alipay') === search.has('stripe')) return
  const gateway: Gateway = search.has('stripe') ? 'stripe' : 'alipay'
  if (search.get(gateway) !== 'return' || search.getAll(gateway).length !== 1) return
  const ids = search.getAll('order')
  if (ids.length === 1 && /^[a-zA-Z0-9_-]{1,64}$/.test(ids[0])) return {id: ids[0], gateway}
}
