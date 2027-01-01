// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import type { Model, Order } from './api/client'
import { gib } from './domain'

export type AfterSales = Model['AfterSales']
export type Refund = Model['RefundInfo']
export type Action = Model['RefundInput']['action'] | 'compensate'
export type Unit = 'days' | 'GiB'

const refunds: Record<Refund['state'], string> = {
  requested: '退款待审核', rejected: '退款已驳回', approved: '退款已批准', processing: '退款处理中',
  verifying: '正在核实退款结果', refunded: '已全额退款', failed: '退款失败', attention: '退款待人工核实',
}

export function refundText(state: string) {
  return Object.hasOwn(refunds, state) ? refunds[state as Refund['state']] : '退款状态待确认'
}

export function needsReview(state?: string) {
  return state === 'requested' || state === 'attention'
}

export function approvalMessage(refund?: Refund) {
  if (refund?.state !== 'requested' || !refund.approvalBlock) return ''
  switch (refund.approvalBlock) {
    case 'syncing': return '正在等待主控确认暂停状态和最新用量，暂时无法批准退款。页面会自动刷新。'
    case 'usage': return '订阅已产生用量，无法批准全额退款。请核实用量后处理申请。'
    case 'ineligible': return '订单或订阅当前不符合退款条件，无法批准退款。请核实订单和订阅状态。'
    default: return '暂时无法批准退款，请核实最新状态。'
  }
}

export const compensationStatus: Record<Model['CompensationInfo']['state'], string> = {
  pending: '后台处理中', applied: '已生效', expired: '已到期，交付未确认',
}

export function blocksDelivery(state?: string) {
  return !!state && state !== 'rejected' && state !== 'failed'
}

export function refundHelp(state?: string) {
  if (!state) return ''
  if (state === 'refunded') return '已全额退款，本单不再提供服务。可在订单售后查看权限回收进度。'
  return refundText(state) + (blocksDelivery(state)
    ? '，本单交付与服务已暂停。' : '，本次退款冻结已解除。如有疑问，请提交工单。')
}

export function showAfterSales(order: Order) {
  return !!order.refundState || ['paid', 'processing', 'partial', 'delivered', 'failed'].includes(order.status)
}

export function afterSalesUpdating(data?: AfterSales) {
  return !!data && (['approved', 'processing', 'verifying'].includes(data.refund?.state ?? '') ||
    data.refund?.approvalBlock === 'syncing' ||
    data.refund?.access === 'revoking' || data.compensations.some(item => item.state === 'pending'))
}

export function compensation(unit: Unit, value: string) {
  if (!/^[1-9]\d{0,3}$/.test(value) || Number(value) > (unit === 'days' ? 365 : 1024)) return
  return unit === 'days' ? {days: Number(value), quotaBytes: '0'} : {days: 0, quotaBytes: String(BigInt(value) * gib)}
}

export function reasonError(reason: string) {
  const text = reason.trim()
  const length = Array.from(text).length
  if (length < 2 || length > 256) return '请填写 2 至 256 字的原因。'
  if (text.includes('\0') || /[\r\n]/.test(text)) return '请使用单行文字，不要包含换行或空字符。'
}
