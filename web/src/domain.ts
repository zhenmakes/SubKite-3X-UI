// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import type { Order, Subscription } from './api/client'

export const gib = 1073741824n

export function formatGB(bytes: string) {
  const n = BigInt(bytes)
  const rounded = (n * 100n + gib / 2n) / gib
  if (n > 0n && rounded === 0n) return '< 0.01 GiB'
  return `${rounded / 100n}${rounded % 100n ? '.' + String(rounded % 100n).padStart(2, '0').replace(/0$/, '') : ''} GiB`
}

export function usage(usedBytes: string, totalBytes: string) {
  const used = BigInt(usedBytes)
  const total = BigInt(totalBytes)
  const remaining = total > used ? total - used : 0n
  return {
    remaining: formatGB(remaining.toString()),
    percent: total > 0n ? Number(1000n * (total - remaining) / total) / 10 : 0,
  }
}

export function money(minor: string, currency: string) {
  const symbol = currency === 'CNY' ? '¥' : currency + ' '
  const n = BigInt(minor)
  return `${symbol}${n / 100n}.${String(n % 100n).padStart(2, '0')}`
}

const dateOptions: Intl.DateTimeFormatOptions = {
  year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
  hourCycle: 'h23',
}
const dateFmt = new Intl.DateTimeFormat('zh-CN', dateOptions)
const secondsFmt = new Intl.DateTimeFormat('zh-CN', {...dateOptions, second: '2-digit'})
export function dateTime(value: string, seconds = false) {
  const date = new Date(value)
  if (!value || !Number.isFinite(date.getTime()) || date.getFullYear() < 1970) return '待确认'
  return (seconds ? secondsFmt : dateFmt).format(date)
}

// Refresh just after the first expiry, with a periodic check for remote sign-outs.
export function sessionRefreshDelay(sessions: {expiresAt: string}[], now: number) {
  let delay = 60_000
  for (const session of sessions) {
    const remaining = Date.parse(session.expiresAt) - now
    if (remaining > 0) delay = Math.min(delay, remaining + 500)
  }
  return Math.max(1000, delay)
}

export const kindText: Record<string, string> = { purchase: '新购', renew: '续费', topup: '加购流量' }
export const statusText: Record<string, string> = {
  pending: '待处理', paid: '已支付', processing: '交付中', partial: '交付待重试',
  failed: '交付失败', delivered: '已交付', cancelled: '已取消', expired: '已过期',
  review: '待核对', returned: '已退回', provisioning: '开通中', active: '使用中', exhausted: '流量已用尽',
  paused: '已暂停', ready: '已就绪',
}
export const isDelivering = (s: string) => ['paid', 'processing', 'partial', 'provisioning'].includes(s)
export const isRetryable = (s: string) => ['failed', 'partial'].includes(s)
export const accessAllowed = (s: string) => s === 'active'
export const canExtend = (s: string) => accessAllowed(s) || s === 'exhausted'
export const waitingForPanel = (sub: Subscription) => !!sub.xuiDelivery && !!(sub.xuiSyncPending || sub.usageReview)

export function deliveryName(item: {autoDelivery?: boolean; xuiDelivery?: boolean}) {
  return item.autoDelivery ? '3X-UI 自动交付' : item.xuiDelivery ? '真实测试交付' : '本地交付'
}

const checkLabels: Record<NonNullable<Order['paymentCheck']>['state'], string> = {
  pending: '等待首次查单', checking: '正在查单', unconfirmed: '暂未确认付款',
  retrying: '查单异常，等待重试', attention: '查单异常，待人工核实', finished: '查单结束，未确认付款',
}

export function paymentCheckText(check: NonNullable<Order['paymentCheck']>) {
  return Object.hasOwn(checkLabels, check.state) ? checkLabels[check.state] : '查单状态待确认'
}

export function orderSource(order: Pick<Order, 'gifted' | 'legacyPayment' | 'alipayAttempt' | 'stripeAttempt' | 'epusdtAttempt' | 'paymentLive'>) {
  if (order.gifted) return '管理员赠送'
  if (order.legacyPayment) return '历史模拟订单'
  if (order.epusdtAttempt) return 'EPUSDT 正式支付'
  if (order.stripeAttempt) return order.paymentLive ? 'Stripe 正式支付' : 'Stripe 沙箱'
  return order.alipayAttempt ? (order.paymentLive ? '支付宝正式支付' : '支付宝沙箱') : ''
}

export function canGrant(order: Pick<Order, 'status' | 'ownerId' | 'gifted' | 'legacyPayment' | 'alipayAttempt' | 'stripeAttempt' |
  'epusdtAttempt' | 'reviewPending' | 'xuiDelivery' | 'xuiTestPanel' | 'autoDelivery'>) {
  return order.status === 'pending' && !!order.ownerId?.trim() && !order.gifted && !order.legacyPayment && !order.alipayAttempt &&
    !order.stripeAttempt && !order.epusdtAttempt && order.reviewPending === 0 &&
    (order.autoDelivery ? !!order.xuiDelivery && !order.xuiTestPanel : !order.xuiDelivery || !!order.xuiTestPanel?.trim())
}

export function fullLink(value: string, origin: string) {
  const url = new URL(value, origin)
  if (url.origin !== origin || !url.pathname.startsWith('/sub/')) throw new Error('订阅链接地址异常，请联系管理员。')
  return url.href
}
