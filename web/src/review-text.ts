// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import type { Order, PaymentReview } from './api/client'
import { money } from './domain'

export const reviewStates = [
  ['', '全部'], ['open', '待核对'], ['checking', '核对中'], ['returned', '已退回'],
]

const categories: Record<string, string> = {
  duplicate: '重复付款', cancelled: '订单已取消', expired: '订单已过期', amount: '金额不符',
  currency: '币种不符', target: '目标订阅不可用', legacy: '历史异常',
}

export function category(code: string) {
  return Object.hasOwn(categories, code) ? categories[code] : '其他异常'
}

export function nextReview(state: string) {
  if (state === 'open') return {action: 'start', title: '开始核对'}
  if (state === 'checking') return {action: 'record_return', title: '登记已退回'}
}

// Receipts may name arbitrary currencies with different minor units.
// Display unknown scales verbatim and never infer a conversion rate.
export function reviewAmount(minor: string, currency: string) {
  if (currency === 'CNY') return 'CNY ' + money(minor, currency)
  return (currency === 'OTHER' ? '未知币种' : currency) + ' ' + minor + '（最小单位）'
}

export function difference(item: PaymentReview) {
  if (item.expectedCurrency !== item.receivedCurrency || item.receivedCurrency === 'OTHER') return '币种不同或未知，不折算差额'
  const delta = BigInt(item.receivedMinor) - BigInt(item.expectedMinor)
  if (delta === 0n) return '金额与币种一致'
  return (delta > 0n ? '回执多 ' : '回执少 ') + reviewAmount(String(delta > 0n ? delta : -delta), item.expectedCurrency)
}

export function reviewSummary(order: Pick<Order, 'reviewPending' | 'reviewReturned'>) {
  const counts = []
  if (order.reviewPending > 0) counts.push(order.reviewPending + ' 笔待处理')
  if (order.reviewReturned > 0) counts.push(order.reviewReturned + ' 笔已退回')
  return counts.join(' · ')
}
