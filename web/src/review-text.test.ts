// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { describe, expect, it } from 'vitest'
import type { PaymentReview } from './api/client'
import { category, difference, nextReview, reviewAmount, reviewSummary } from './review-text'

const item: PaymentReview = {
  id: '123', orderId: 'example', planName: '测试套餐', code: 'amount', state: 'open', revision: 1,
  expectedMinor: '9007199254740992', receivedMinor: '9007199254740993', expectedCurrency: 'CNY', receivedCurrency: 'CNY',
  createdAt: '2026-12-01T10:00:00Z', updatedAt: '2026-12-01T10:00:00Z',
}

describe('付款核对', () => {
  it('精确比较最小货币单位，不对币种不同或未知的回执计算差额', () => {
    expect(difference(item)).toBe('回执多 CNY ¥0.01')
    expect(difference({...item, expectedMinor: '9007199254740994'})).toBe('回执少 CNY ¥0.01')
    expect(difference({...item, expectedMinor: item.receivedMinor})).toBe('金额与币种一致')
    for (const currency of ['JPY', 'OTHER']) {
      expect(difference({...item, receivedCurrency: currency})).toContain('不折算')
      expect(reviewAmount('1250', currency)).toContain('1250（最小单位）')
    }
  })

  it('仅核对中允许登记已退回，已退回和未知状态无操作', () => {
    expect(nextReview('open')?.action).toBe('start')
    expect(nextReview('checking')).toEqual({action: 'record_return', title: '登记已退回'})
    expect(nextReview('returned')).toBeUndefined()
    expect(nextReview('other')).toBeUndefined()
    for (const code of ['duplicate', 'cancelled', 'expired', 'amount', 'currency', 'target', 'legacy']) {
      expect(category(code)).not.toBe('其他异常')
    }
    expect(category('__proto__')).toBe('其他异常')
  })

  it('正常订单不附加异常说明，待处理和已退回分开计数', () => {
    expect(reviewSummary({reviewPending: 0, reviewReturned: 0})).toBe('')
    expect(reviewSummary({reviewPending: 2, reviewReturned: 1})).toBe('2 笔待处理 · 1 笔已退回')
  })
})
