// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { describe, expect, it } from 'vitest'
import { isDelivering, isRetryable, statusText } from './domain'
import { notificationText } from './notification-text'

describe('站内通知', () => {
  it('到期和额度阈值明确显示，且可直接定位订阅', () => {
    for (const days of [7, 3, 1]) {
      expect(notificationText('subscription.expiry_' + days)).toMatchObject({
        title: '订阅将在 ' + days + ' 天内到期', resource: 'subscription', tone: 'attention',
      })
    }
    for (const n of [80, 90]) {
      expect(notificationText('subscription.usage_' + n)).toMatchObject({
        title: '流量使用已达 ' + n + '%', resource: 'subscription', tone: 'attention',
      })
    }
  })
  it('赠送通知指向订单，明确免费且仍需交付', () => {
    const grant = notificationText('order.granted')
    expect(grant).toMatchObject({title: '管理员已赠送权益', resource: 'order', tone: 'success'})
    expect(grant.detail).toContain('免费')
    expect(grant.detail).toContain('交付进度')
  })
  it('付款和交付通知指向订单，交付重试不承诺线路已开通', () => {
    for (const kind of ['payment.applied', 'payment.review', 'payment.returned', 'delivery.delivered', 'delivery.partial', 'delivery.failed']) {
      expect(notificationText(kind).resource).toBe('order')
    }
    expect(notificationText('delivery.partial')).toMatchObject({title: '订单交付待重试', tone: 'attention'})
    expect(statusText.partial).toBe('交付待重试')
    expect(isDelivering('partial')).toBe(true)
    expect(isRetryable('partial')).toBe(true)
  })
  it('订阅通知指向订阅，未知事件不渲染原始数据或跳转', () => {
    for (const kind of ['subscription.pause', 'subscription.resume', 'subscription.link', 'subscription.link_revoked', 'subscription.exhausted']) {
      expect(notificationText(kind).resource).toBe('subscription')
    }
    for (const kind of ['unexpected', 'subscription.unknown', '__proto__', 'constructor']) {
      expect(notificationText(kind)).toMatchObject({title: '账户动态', resource: null})
    }
  })
})
