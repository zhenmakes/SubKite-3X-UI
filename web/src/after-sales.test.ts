// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { describe, expect, it } from 'vitest'
import { afterSalesUpdating, approvalMessage, blocksDelivery, compensation, compensationStatus, needsReview, reasonError,
  refundHelp, refundText, type AfterSales, type Refund } from './after-sales'
import { notificationText } from './notification-text'

describe('订单售后', () => {
  it('待审核和待核实需要人工介入，失败和驳回解除本次冻结', () => {
    for (const state of ['requested', 'attention']) expect(needsReview(state)).toBe(true)
    for (const state of ['approved', 'processing', 'verifying', 'refunded']) {
      expect(needsReview(state)).toBe(false)
      expect(blocksDelivery(state)).toBe(true)
    }
    for (const state of [undefined, 'rejected', 'failed']) expect(blocksDelivery(state)).toBe(false)
    expect(refundHelp('refunded')).toContain('权限回收')
    expect(refundText('__proto__')).toBe('退款状态待确认')
  })

  it('补偿只能使用整天或整 GiB，按十进制字节串提交', () => {
    expect(compensation('days', '1')).toEqual({days: 1, quotaBytes: '0'})
    expect(compensation('days', '365')).toEqual({days: 365, quotaBytes: '0'})
    expect(compensation('days', '366')).toBeUndefined()
    expect(compensation('GiB', '1')).toEqual({days: 0, quotaBytes: '1073741824'})
    expect(compensation('GiB', '1024')).toEqual({days: 0, quotaBytes: '1099511627776'})
    for (const input of ['', '0', '01', '-1', '1.5', '1e2', '1025', '1 ']) {
      expect(compensation('GiB', input)).toBeUndefined()
    }
  })

  it('退款成功后继续跟踪权限回收，补偿生效后停止刷新', () => {
    const refund = {state: 'refunded', access: 'revoking', revision: 4, amountMinor: '1000', currency: 'CNY',
      createdAt: '2026-12-01T03:04:05Z', updatedAt: '2026-12-01T03:04:09Z'} as const
    const data: AfterSales = {canCompensate: false, canRequestRefund: false, refund, compensations: []}
    expect(afterSalesUpdating(data)).toBe(true)
    expect(afterSalesUpdating({...data, refund: {...refund, access: 'revoked'}})).toBe(false)
    const item = {days: 2, quotaBytes: '0', createdAt: refund.createdAt}
    expect(afterSalesUpdating({...data, refund: undefined, compensations: [{...item, state: 'pending'}]})).toBe(true)
    expect(afterSalesUpdating({...data, refund: undefined, compensations: [{...item, state: 'applied'}]})).toBe(false)
    expect(afterSalesUpdating({...data, refund: undefined, compensations: [{...item, state: 'expired'}]})).toBe(false)
    expect(compensationStatus.expired).toContain('交付未确认')
  })

  it('审核时区分主控同步、已产生用量和资格变化，主控未确认时加快刷新', () => {
    const refund: Refund = {state: 'requested', access: 'frozen', revision: 1, amountMinor: '1000', currency: 'CNY',
      createdAt: '2026-12-01T03:04:05Z', updatedAt: '2026-12-01T03:04:05Z'}
    const data: AfterSales = {canCompensate: false, canRequestRefund: false, refund, compensations: []}
    expect(approvalMessage(refund)).toBe('')
    expect(approvalMessage({...refund, approvalBlock: 'syncing'})).toContain('主控')
    expect(approvalMessage({...refund, approvalBlock: 'usage'})).toContain('已产生用量')
    expect(approvalMessage({...refund, approvalBlock: 'ineligible'})).toContain('不符合退款条件')
    expect(afterSalesUpdating({...data, refund: {...refund, approvalBlock: 'syncing'}})).toBe(true)
    expect(afterSalesUpdating({...data, refund: {...refund, approvalBlock: 'usage'}})).toBe(false)
  })

  it('退款和补偿站内通知都链接到订单', () => {
    for (const event of ['refund.requested', 'refund.rejected', 'refund.refunded', 'refund.failed', 'order.compensated']) {
      expect(notificationText(event).resource).toBe('order')
    }
  })
  it('与服务端一致，按 Unicode 字符校验单行原因', () => {
    for (const invalid of ['  错  ', '退\n款', '退\0款', '退'.repeat(257)]) expect(reasonError(invalid)).toBeTruthy()
    expect(reasonError('  退款  ')).toBeUndefined()
    expect(reasonError('🪁'.repeat(256))).toBeUndefined()
  })
})
