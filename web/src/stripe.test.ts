// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { describe, expect, it } from 'vitest'
import { stripeDefaults, stripeInput } from './stripe-input'
import { checkoutReturn, checkoutActions, checkoutDestination, channelName } from './checkout'

describe('Stripe 渠道设置', () => {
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
      expect(first.parse({...form, apiKey: key})).toEqual({enabled: true, sandbox: true, revision: 3, reason: '更新配置', apiKey: key})
    }
  })

  it('留空保留，显式移除提交空串，轮换 API 密钥不静默沿用原签名密钥', () => {
    expect(config.parse({...form, enabled: false})).toEqual({enabled: false, sandbox: true, revision: 3, reason: '更新配置'})
    expect(config.safeParse({...form, apiKey}).success).toBe(false)
    expect(config.safeParse({...form, apiKey, webhookSecret: 'bad'}).success).toBe(false)
    expect(config.safeParse({...form, apiKey, webhookSecret: webhookSecret + 'x'.repeat(495)}).success).toBe(false)
    expect(config.parse({...form, apiKey, webhookSecret})).toMatchObject({apiKey, webhookSecret})
    expect(config.parse({...form, apiKey, removeWebhook: true})).toMatchObject({apiKey, webhookSecret: ''})
    expect(config.safeParse({...form, webhookSecret, removeWebhook: true}).success).toBe(false)
  })

  it('生产收款需要明确确认、生产密钥和签名密钥，不能复用沙箱信息', () => {
    const liveKey = apiKey.replace('test', 'live')
    const live = {...form, sandbox: false, confirmLive: true}
    for (const override of [{}, {webhookSecret}, {apiKey: liveKey}, {apiKey, webhookSecret},
      {apiKey: liveKey, webhookSecret, confirmLive: false}, {apiKey: liveKey.replace('rk', 'pk'), webhookSecret}]) {
      expect(config.safeParse({...live, ...override}).success).toBe(false)
    }
    for (const key of [liveKey, liveKey.replace('rk', 'sk')]) {
      expect(config.parse({...live, apiKey: key, webhookSecret})).toMatchObject({
        sandbox: false, enabled: true, confirmLive: true, apiKey: key, webhookSecret,
      })
    }
    const both = stripeInput({...saved, alternate: {hasKey: true, hasWebhookSecret: true}})
    expect(both.parse(live)).toEqual({enabled: true, sandbox: false, revision: 3, reason: '更新配置', confirmLive: true})
    expect(both.safeParse({...live, apiKey: liveKey}).success).toBe(false)
    expect(both.safeParse({...live, removeWebhook: true}).success).toBe(false)
    expect(both.parse({...live, enabled: false})).not.toHaveProperty('confirmLive')
    expect(both.parse({...live, sandbox: true})).not.toHaveProperty('confirmLive')
    expect(stripeDefaults({...saved, sandbox: false})).toMatchObject({sandbox: false, confirmLive: false})
  })
})

describe('Stripe 托管收银台', () => {
  const now = Date.parse('2030-01-01T00:00:00Z')
  const order = {status: 'pending', payBefore: '2030-01-01T00:31:00Z', amountMinor: '1', currency: 'CNY',
    reviewPending: 0, reviewReturned: 0}
  const site = {stripeSandbox: true, alipaySandbox: true}
  const stripe = {...order, stripeAttempt: true}
  it('自动交付仅允许正式收款，测试交付或交付标记不一致时不展示支付入口', () => {
    const auto = {...order, amountMinor: '100', xuiDelivery: true, autoDelivery: true}
    const mixed = {alipaySandbox: true, stripeLive: true, epusdtLive: true, epusdtOrigin: 'https://pay.example.test'}
    expect(channelName(mixed, 'CNY', '100', true)).toBe('Stripe 正式支付或EPUSDT 正式支付')
    expect(channelName(site, 'CNY', '100', true)).toBe('')
    expect(checkoutActions(auto, mixed, now)).toMatchObject({checkout: false, stripe: true, epusdt: true})
    expect(checkoutActions(auto, {alipayLive: true, stripeSandbox: true}, now)).toMatchObject({checkout: true, stripe: false})
    expect(checkoutActions(auto, site, now)).toMatchObject({checkout: false, stripe: false, epusdt: false})
    expect(checkoutActions({...auto, autoDelivery: false}, mixed, now)).toEqual({})
    expect(checkoutActions({...auto, xuiDelivery: false}, mixed, now)).toEqual({})
  })
  it('两渠道只在未发起时可选，首次打开需剩余至少 31 分钟，原交易只允许原渠道', () => {
    expect(checkoutActions(order, site, now)).toMatchObject({checkout: true, stripe: true, check: false})
    expect(checkoutActions(order, site, now + 1)).toMatchObject({checkout: true, stripe: false, stripeClosing: true})
    expect(checkoutActions({...order, alipayAttempt: true}, site, now)).toMatchObject({checkout: true, stripe: false, check: true})
    expect(checkoutActions(stripe, site, now + 30 * 60000)).toMatchObject({checkout: false, stripe: true, check: true})
    expect(checkoutActions(stripe, site, now + 31 * 60000)).toMatchObject({checkout: false, stripe: false, check: true})
    expect(checkoutActions(stripe, {alipaySandbox: true}, now)).toMatchObject({checkout: false, stripe: false, check: true})
    for (const status of ['cancelled', 'expired']) expect(checkoutActions({...stripe, status}, {}, now)).toEqual({check: true})
    for (const patch of [{gifted: true}, {legacyPayment: true}, {xuiDelivery: true}, {reviewPending: 1},
      {reviewReturned: 1}, {status: 'delivered'}, {alipayAttempt: true}, {currency: 'USD'}]) {
      expect(checkoutActions({...stripe, ...patch}, site, now)).toEqual({})
    }
  })
  it('首页只展示适用的测试渠道，Stripe 金额至多 8 位分', () => {
    expect(channelName(site, 'CNY', '99999999')).toContain('Stripe')
    expect(channelName(site, 'CNY', '100000000')).toBe('支付宝沙箱')
    expect(channelName({stripeSandbox: true}, 'CNY', '1')).toBe('Stripe 沙箱')
    expect(channelName({stripeSandbox: true}, 'CNY', '0')).toBe('')
    expect(checkoutActions({...order, amountMinor: '100000000'}, site, now).stripe).toBe(false)
  })
  it('只接受 HTTPS 托管收银台，保留片段，拒绝渠道错配和过期会话', () => {
    const url = 'https://checkout.stripe.com/c/pay/example#fragment'
    const result = {method: 'stripe', url, expiresAt: order.payBefore} as const
    expect(checkoutDestination('stripe', result, order.payBefore, now)).toBe(url)
    for (const patch of [{url: url.replace('https', 'http')}, {url: url.replace('.com/', '.com@example.org/')},
      {url: url.replace('.com/', '.com.example.org/')}, {url: url.replace('.com/', '.com:443/')},
      {url: 'javascript:void(0)'}, {url: url + '\n'}, {url: url.replace('example', 'cs_live_example')},
      {method: undefined}, {expiresAt: undefined}, {expiresAt: '2029-01-01T00:00:00Z'}, {qrCode: 'unexpected'}]) {
      expect(() => checkoutDestination('stripe', {...result, ...patch}, order.payBefore, now)).toThrow()
    }
    expect(() => checkoutDestination('wap', result, order.payBefore, now)).toThrow()
  })
  it('切换后原订单只能查单，续费和加购保持首次购买环境', () => {
    const mixed = {alipaySandbox: true, stripeLive: true}
    expect(channelName(mixed)).toBe('支付宝沙箱或Stripe 正式支付')
    expect(checkoutActions(stripe, mixed, now)).toMatchObject({checkout: false, stripe: false, check: true})
    expect(checkoutActions({...stripe, paymentLive: true}, mixed, now).stripe).toBe(true)
    expect(checkoutActions({...order, targetLive: true}, mixed, now)).toMatchObject({checkout: false, stripe: true})
    expect(checkoutActions({...order, targetLive: false}, mixed, now)).toMatchObject({checkout: true, stripe: false})
    expect(checkoutActions(order, {...mixed, stripeSandbox: true}, now).stripe).toBe(false)
  })
  it('正式跳转必须同时匹配用户确认、服务端环境和渠道地址', () => {
    for (const method of ['stripe', 'desktop', 'qr'] as const) {
      const gateway = method === 'stripe' ? 'https://checkout.stripe.com/c/pay/cs_live_example'
        : 'https://openapi.alipay.com/gateway.do?example=1'
      const result = {method, expiresAt: order.payBefore, live: true,
        ...(method === 'qr' ? {qrCode: 'sample'} : {url: gateway})}
      expect(() => checkoutDestination(method, result, order.payBefore, now)).toThrow()
      expect(() => checkoutDestination(method, {...result, live: undefined}, order.payBefore, now, true)).toThrow()
      const dest = checkoutDestination(method, result, order.payBefore, now, true)
      if (method === 'qr') expect(dest).toMatchObject({live: true, qrCode: 'sample'})
      else {
        expect(dest).toBe(gateway)
        const url = gateway.replace('cs_live_', 'cs_test_').replace('openapi.alipay.com', 'openapi-sandbox.dl.alipaydev.com')
        expect(() => checkoutDestination(method, {...result, url}, order.payBefore, now, true)).toThrow()
      }
    }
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
