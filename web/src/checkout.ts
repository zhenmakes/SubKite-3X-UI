// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import type { Model, Order, SiteSettings } from './api/client'

export type CheckoutMethod = Model['CheckoutMethod']
export const gateways = ['alipay', 'stripe', 'epusdt'] as const
export type Gateway = typeof gateways[number]
export type ScanPayment = {live?: boolean; qrCode: string; expiresAt: number}
type Channels = Pick<SiteSettings, 'alipaySandbox' | 'stripeSandbox' | 'alipayLive' | 'stripeLive' | 'epusdtLive' | 'epusdtOrigin'>

function validAmount(currency: string, minor: string) {
  return currency === 'CNY' && /^[1-9]\d{0,10}$/.test(minor) && Number(minor) <= 10_000_000_000
}

function supportsEpusdt(site: Channels | undefined, minor?: string) {
  return !!site?.epusdtLive && !!site.epusdtOrigin && (minor === undefined || Number(minor) > 1)
}

export function hasLiveChannel(site: Channels | undefined, minor?: string) {
  return !!site?.alipayLive || (!!site?.stripeLive && (minor === undefined || minor.length <= 8)) || supportsEpusdt(site, minor)
}

export function channelName(site: Channels | undefined, currency?: string, minor?: string, liveOnly = false) {
  if (minor !== undefined && (!currency || !validAmount(currency, minor))) return ''
  const alipay = site?.alipayLive ? '支付宝正式支付' : !liveOnly && site?.alipaySandbox ? '支付宝沙箱' : ''
  const stripe = minor !== undefined && minor.length > 8 ? ''
    : site?.stripeLive ? 'Stripe 正式支付' : !liveOnly && site?.stripeSandbox ? 'Stripe 沙箱' : ''
  const epusdt = supportsEpusdt(site, minor) ? 'EPUSDT 正式支付' : ''
  if (alipay && stripe && !hasLiveChannel(site, minor)) return '支付宝或 Stripe 沙箱'
  return [alipay, stripe, epusdt].filter(Boolean).join('或')
}

type Payable = Pick<Order, 'status' | 'currency' | 'amountMinor' | 'payBefore' | 'legacyPayment' | 'gifted' |
  'xuiDelivery' | 'autoDelivery' | 'paymentLive' | 'targetLive' | 'alipayAttempt' | 'stripeAttempt' | 'epusdtAttempt' | 'reviewPending' | 'reviewReturned'>

export function paymentAttempts(order: Payable) {
  return gateways.filter(gateway => order[`${gateway}Attempt`])
}

export function checkoutActions(order: Payable | undefined, site: Channels | undefined, now: number) {
  // Local orders have neither flag. Test grants have only xuiDelivery and never accept payment.
  if (!order || order.gifted || order.legacyPayment || !!order.xuiDelivery !== !!order.autoDelivery || order.reviewPending > 0 ||
    order.reviewReturned > 0 || !validAmount(order.currency, order.amountMinor)) return {}
  const attempts = paymentAttempts(order)
  if (attempts.length > 1) return {}
  const check = attempts.length === 1
  if (order.status === 'expired' || order.status === 'cancelled') return {check}
  if (order.status !== 'pending') return {}
  const remaining = Date.parse(order.payBefore) - now
  const allowed = (gateway: Gateway, sandbox?: boolean, live?: boolean) =>
    !!sandbox !== !!live && (!order.autoDelivery || !!live) && (!check || (attempts[0] === gateway && !!order.paymentLive === !!live)) &&
    (order.targetLive === undefined || order.targetLive === !!live)
  const alipay = allowed('alipay', site?.alipaySandbox, site?.alipayLive)
  const stripe = allowed('stripe', site?.stripeSandbox, site?.stripeLive) && order.amountMinor.length <= 8
  const stripeReady = order.stripeAttempt ? remaining > 0 : remaining >= 31 * 60_000
  const epusdt = allowed('epusdt', false, supportsEpusdt(site, order.amountMinor))
  const epusdtReady = order.epusdtAttempt ? remaining > 0 : remaining >= 60_000
  return {
    checkout: alipay && remaining >= 60_000,
    stripe: stripe && stripeReady,
    epusdt: epusdt && epusdtReady,
    check,
    closing: (alipay && remaining < 60_000) || (epusdt && !epusdtReady),
    stripeClosing: stripe && !stripeReady,
  }
}

export function alipayURL(value: string, live = false) {
  const gateway = live ? 'https://openapi.alipay.com/gateway.do' : 'https://openapi-sandbox.dl.alipaydev.com/gateway.do'
  if (!value.startsWith(gateway + '?') || /[#\s\p{Cc}]/u.test(value) || value.length <= gateway.length + 1) {
    throw new Error('支付宝地址异常，已阻止跳转。')
  }
  return value
}

function stripeURL(value: string, live: boolean) {
  // Checkout appends a fragment. Preserve it and never surface the URL in errors.
  if (!value.startsWith('https://checkout.stripe.com/') || /[\s\\\p{Cc}]/u.test(value) ||
    (live ? !/^\/(c\/)?pay\/cs_live_[a-zA-Z0-9_-]+$/.test(new URL(value).pathname) : value.includes('cs_live_')) ||
    new URL(value).pathname === '/') {
    throw new Error('Stripe 收银台地址异常，已阻止跳转。')
  }
  return value
}

function epusdtURL(value: string, origin?: string) {
  // Both the origin and the unmodified path must match. Disallow credentials,
  // encoded path tricks, extra parameters and fragments.
  if (origin?.startsWith('https://') && URL.canParse(value)) {
    const url = new URL(value)
    if (url.origin === origin && value === origin + url.pathname && /^\/pay\/checkout-counter\/[A-Za-z0-9_-]{1,64}$/.test(url.pathname)) {
      return value
    }
  }
  throw new Error('EPUSDT 收银台地址异常，已阻止跳转。')
}

// Accept the old URL-only response exclusively for desktop checkout.
// A QR payload is opaque data for the local renderer, never a link to open.
export function checkoutDestination(method: CheckoutMethod, result: Partial<Model['Checkout']>, payBefore: string, now: number,
  live = false, epusdtOrigin?: string) {
  const invalid = new Error('支付信息异常，请重新打开订单。')
  if ((result.live ?? false) !== live) throw invalid
  if (result.method !== method && !(!live && result.method === undefined && method === 'desktop')) throw invalid
  const {qrCode, expiresAt} = result
  const expiry = expiresAt === undefined && (method === 'desktop' || method === 'wap') ? payBefore : expiresAt
  if (typeof expiry !== 'string') throw invalid
  const deadline = Math.min(Date.parse(expiry), Date.parse(payBefore))
  if (!Number.isFinite(deadline)) throw invalid
  if (deadline <= now) throw new Error(method === 'qr' ? '二维码已过期，请重新发起扫码支付。' : '支付链接已过期，请重新打开订单。')
  if (method !== 'qr') {
    if (typeof result.url !== 'string' || qrCode !== undefined) throw invalid
    if (method === 'epusdt') {
      if (!live) throw invalid
      return epusdtURL(result.url, epusdtOrigin)
    }
    return method === 'stripe' ? stripeURL(result.url, live) : alipayURL(result.url, live)
  }
  // Bound the UTF-8 byte length for a single QR symbol at level M.
  if (result.url !== undefined || typeof qrCode !== 'string' || !qrCode || /[\s\p{Cc}\p{Cs}]/u.test(qrCode) ||
    new TextEncoder().encode(qrCode).length > 2048) throw invalid
  return live ? {qrCode, expiresAt: deadline, live} : {qrCode, expiresAt: deadline}
}

// Return parameters only identify which order to fetch. Payment status always
// comes from the authenticated API, even if the browser was redirected.
export function checkoutReturn(search: URLSearchParams) {
  const matches = gateways.filter(gateway => search.has(gateway))
  if (matches.length !== 1) return
  const [gateway] = matches
  if (search.get(gateway) !== 'return' || search.getAll(gateway).length !== 1) return
  const ids = search.getAll('order')
  if (ids.length === 1 && /^[a-zA-Z0-9_-]{1,64}$/.test(ids[0])) return {id: ids[0], gateway}
}
