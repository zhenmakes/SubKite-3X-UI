// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { describe, expect, it } from 'vitest'
import { stripeDefaults, stripeInput } from './stripe-input'
import { checkoutReturn, sandboxActions, sandboxDestination, sandboxName } from './checkout'

describe('Stripe 沙箱设置', () => {
  const saved = {enabled: true, revision: 3, hasKey: true, hasWebhookSecret: true, webhookUrl: '', returnUrl: ''}
  const form = {...stripeDefaults(saved), reason: ' 更新配置 '}
  const apiKey = ['rk', 'test', 'x'.repeat(12)].join('_')
  const webhookSecret = 'whsec_' + 'x'.repeat(12)
  const config = stripeInput(saved)

  it('首次启用需要测试密钥，拒绝生产、可发布、格式不符及过长或写入审计原因的凭证', () => {
    const first = stripeInput({...saved, hasKey: false, hasWebhookSecret: false})
    for (const key of ['', apiKey.slice(1), apiKey.slice(0, -1), apiKey + ' ', apiKey + '\n',
      apiKey.replace('test', 'live'), apiKey.replace('rk', 'pk'), apiKey + '长', apiKey + 'x'.repeat(493), apiKey + '!']) {
      expect(first.safeParse({...form, apiKey: key}).success).toBe(false)
    }
    for (const reason of [apiKey, webhookSecret]) expect(config.safeParse({...form, reason}).success).toBe(false)
    for (const key of [apiKey, apiKey.replace('rk', 'sk')]) {
      expect(first.parse({...form, apiKey: key})).toEqual({enabled: true, revision: 3, reason: '更新配置', apiKey: key})
    }
  })

  it('留空保留，显式移除提交空串，轮换 API 密钥不静默沿用原签名密钥', () => {
    expect(config.parse({...form, enabled: false})).toEqual({enabled: false, revision: 3, reason: '更新配置'})
    expect(config.safeParse({...form, apiKey}).success).toBe(false)
    expect(config.safeParse({...form, apiKey, webhookSecret: 'bad'}).success).toBe(false)
    expect(config.safeParse({...form, apiKey, webhookSecret: webhookSecret + 'x'.repeat(495)}).success).toBe(false)
    expect(config.parse({...form, apiKey, webhookSecret})).toMatchObject({apiKey, webhookSecret})
    expect(config.parse({...form, apiKey, removeWebhook: true})).toMatchObject({apiKey, webhookSecret: ''})
    expect(config.safeParse({...form, webhookSecret, removeWebhook: true}).success).toBe(false)
  })
})

describe('Stripe 托管收银台', () => {
  const now = Date.parse('2030-01-01T00:00:00Z')
  const order = {status: 'pending', payBefore: '2030-01-01T00:31:00Z', amountMinor: '1', currency: 'CNY',
    reviewPending: 0, reviewReturned: 0}
  const site = {stripeSandbox: true, alipaySandbox: true}
  const stripe = {...order, stripeAttempt: true}
  it('两渠道只在未发起时可选，首次打开需剩余至少 31 分钟，原交易只允许原渠道', () => {
    expect(sandboxActions(order, site, now)).toMatchObject({checkout: true, stripe: true, check: false})
    expect(sandboxActions(order, site, now + 1)).toMatchObject({checkout: true, stripe: false, stripeClosing: true})
    expect(sandboxActions({...order, alipayAttempt: true}, site, now)).toMatchObject({checkout: true, stripe: false, check: true})
    expect(sandboxActions(stripe, site, now + 30 * 60000)).toMatchObject({checkout: false, stripe: true, check: true})
    expect(sandboxActions(stripe, site, now + 31 * 60000)).toMatchObject({checkout: false, stripe: false, check: true})
    expect(sandboxActions(stripe, {alipaySandbox: true}, now)).toMatchObject({checkout: false, stripe: false, check: true})
    for (const status of ['cancelled', 'expired']) expect(sandboxActions({...stripe, status}, {}, now)).toEqual({check: true})
    for (const patch of [{gifted: true}, {legacyPayment: true}, {xuiDelivery: true}, {reviewPending: 1},
      {reviewReturned: 1}, {status: 'delivered'}, {alipayAttempt: true}, {currency: 'USD'}]) {
      expect(sandboxActions({...stripe, ...patch}, site, now)).toEqual({})
    }
  })
  it('首页只展示适用的测试渠道，Stripe 金额至多 8 位分', () => {
    expect(sandboxName(site, 'CNY', '99999999')).toContain('Stripe')
    expect(sandboxName(site, 'CNY', '100000000')).toBe('支付宝沙箱')
    expect(sandboxName({stripeSandbox: true}, 'CNY', '1')).toBe('Stripe 沙箱')
    expect(sandboxName({stripeSandbox: true}, 'CNY', '0')).toBe('')
    expect(sandboxActions({...order, amountMinor: '100000000'}, site, now).stripe).toBe(false)
  })
  it('只接受 HTTPS 托管收银台，保留片段，拒绝渠道错配和过期会话', () => {
    const url = 'https://checkout.stripe.com/c/pay/example#fragment'
    const result = {method: 'stripe', url, expiresAt: order.payBefore} as const
    expect(sandboxDestination('stripe', result, order.payBefore, now)).toBe(url)
    for (const patch of [{url: url.replace('https', 'http')}, {url: url.replace('.com/', '.com@example.org/')},
      {url: url.replace('.com/', '.com.example.org/')}, {url: url.replace('.com/', '.com:443/')},
      {url: 'javascript:void(0)'}, {url: url + '\n'}, {url: url.replace('example', 'cs_live_example')},
      {method: undefined}, {expiresAt: undefined}, {expiresAt: '2029-01-01T00:00:00Z'}, {qrCode: 'unexpected'}]) {
      expect(() => sandboxDestination('stripe', {...result, ...patch}, order.payBefore, now)).toThrow()
    }
    expect(() => sandboxDestination('wap', result, order.payBefore, now)).toThrow()
  })
  it('回跳丢弃结果、会话及金额字段，拒绝混用渠道与重复参数', () => {
    const params = 'stripe=return&order=example'
    expect(checkoutReturn(new URLSearchParams(params + '&session_id=fake&paid=true&amount=999')))
      .toEqual({gateway: 'stripe', id: 'example'})
    for (const extra of ['&alipay=return', '&stripe=return', '&order=other', '/other']) {
      expect(checkoutReturn(new URLSearchParams(params + extra))).toBeUndefined()
    }
  })
})
