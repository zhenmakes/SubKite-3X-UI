// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { describe, expect, it } from 'vitest'
import type { Subscription } from './api/client'
import { canReportUsage, previewUsage, readingBytes, readingText, trustedReadings, usageAttempt } from './usage-input'

const usageAt = '2026-12-01T10:00:00.010Z'
const subscription: Subscription = {
  id: 'subscription', planId: 'test', planName: '测试', status: 'active', version: 1, hasLink: false, linkRevision: '0',
  lines: ['A', 'B'].map(code => ({name: code, code, status: 'ready'})),
  expiresAt: '2027-01-01T10:00:00Z', updatedAt: usageAt, usedBytes: '200', totalBytes: '500',
  usageAt, usageCheckedAt: usageAt, usageReview: false, usageStale: false,
  usageCounters: [{code: 'B', bytes: '10'}, {code: 'A', bytes: '90'}],
}

describe('模拟采集', () => {
  it('按字节无损往返 GiB，非整字节四舍五入，不把非法输入当作零', () => {
    for (const bytes of ['0', '1', '1000', '1073741824', '9007199254740993', '9223372036854775807']) {
      expect(readingBytes(readingText(bytes, 'GiB'), 'GiB')).toBe(bytes)
      expect(readingBytes(readingText(bytes, '字节'), '字节')).toBe(bytes)
    }
    expect(readingBytes('0.1', 'GiB')).toBe('107374182')
    expect(readingBytes('0.2', 'GiB')).toBe('214748365')
    expect(readingBytes('0.5', 'GiB')).toBe('536870912')
    for (const input of ['', ' ', '-1', '+1', '1e3', '01', '1,000', 'NaN', '9223372036854775808']) {
      expect(readingBytes(input, '字节')).toBeUndefined()
      expect(readingBytes(input, 'GiB')).toBeUndefined()
    }
    expect(readingBytes('0.1', '字节')).toBeUndefined()
    expect(readingBytes('0.00000000001', 'GiB')).toBeUndefined()
    expect(readingBytes('8589934592', 'GiB')).toBeUndefined()
  })

  it('历史用量另计，按代码比较可信计数，单条回退整批不增加', () => {
    const fresh = {...subscription, usageAt: '', usageCheckedAt: '', usageCounters: []}
    expect(trustedReadings(fresh)).toEqual(['0', '0'])
    expect(previewUsage(fresh, ['90', '10'])).toMatchObject({delta: '100', projected: '300'})
    expect(trustedReadings(subscription)).toEqual(['90', '10'])
    expect(previewUsage(subscription, ['91', '11'])).toMatchObject({delta: '2', projected: '202', regressions: []})
    expect(previewUsage(subscription, ['89', '200'])).toMatchObject({delta: '0', projected: '200', regressions: ['A']})
    expect(previewUsage({...subscription, usageReview: true}, ['90', '200'])).toMatchObject({delta: '190', projected: '390'})
    expect(previewUsage({...subscription, usageCounters: []}, ['90', '10']).error).toBeTruthy()
    expect(previewUsage(subscription, ['9223372036854775807', '1']).error).toBeTruthy()
    expect(previewUsage(subscription, ['9223372036854775700', '10']).error).toBeTruthy()
  })

  it('月度额度重置后继续使用上期累计读数计算增量，仍拒绝回退', () => {
    const reset = {...subscription, usedBytes: '0', monthlyQuotaBytes: subscription.totalBytes}
    expect(previewUsage(reset, ['91', '19'])).toMatchObject({delta: '10', projected: '10', regressions: []})
    expect(previewUsage(reset, ['89', '19'])).toMatchObject({delta: '0', projected: '0', regressions: ['A']})
    expect(previewUsage({...reset, monthlyQuotaBytes: undefined}, ['91', '19']).error).toBeTruthy()
  })

  it('仅已交付且有效或流量耗尽的订阅允许采集', () => {
    expect(canReportUsage(subscription)).toBe(true)
    expect(canReportUsage({...subscription, status: 'exhausted'})).toBe(true)
    for (const status of ['active', 'exhausted']) {
      expect(canReportUsage({...subscription, status, xuiDelivery: true})).toBe(false)
    }
    for (const status of ['paused', 'expired', 'provisioning', 'unknown']) expect(canReportUsage({...subscription, status})).toBe(false)
    expect(canReportUsage({...subscription, lines: []})).toBe(false)
    expect(canReportUsage({...subscription, lines: [{...subscription.lines[0], status: 'failed'}]})).toBe(false)
  })

  it('同版本、读数、原因重试保留提交时间和请求编号', () => {
    const counters = subscription.usageCounters
    const attempt = usageAttempt(1, counters, '验证')
    expect(new Date(attempt.observedAt).toISOString()).toBe(attempt.observedAt)
    expect(usageAttempt(1, counters.map(c => ({...c})), '验证', attempt)).toEqual(attempt)
    expect(usageAttempt(2, counters, '验证', attempt).requestId).not.toEqual(attempt.requestId)
    expect(usageAttempt(1, counters, '改动', attempt).requestId).not.toEqual(attempt.requestId)
    expect(usageAttempt(1, [{code: 'A', bytes: '3'}], '验证', attempt).requestId).not.toEqual(attempt.requestId)
  })
})
