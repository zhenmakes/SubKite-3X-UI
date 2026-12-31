// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { describe, expect, it } from 'vitest'
import { channelName, checkoutActions, checkoutDestination, checkoutReturn, hasLiveChannel } from './checkout'
import { epusdtDefaults, epusdtInput } from './epusdt-input'

const origin = 'https://pay.example.test'

describe('EPUSDT 渠道配置', () => {
  const saved = {revision: 3, enabled: true, hasSecret: true, pid: 'merchant-1', gatewayUrl: origin, notifyUrl: '', returnUrl: ''}
  const config = epusdtInput(saved)
  const defaults = {...epusdtDefaults(saved), reason: ' 更新商户信息 '}
  const secretKey = 'synthetic-example-credential'

  it('启用必须确认正式收款。停用和重新启用均不回传密钥或回调地址', () => {
    expect(config.safeParse(defaults).success).toBe(false)
    const expected = {revision: 3, pid: saved.pid, gatewayUrl: origin, reason: '更新商户信息'}
    expect(config.parse({...defaults, enabled: false, confirmLive: true})).toEqual({...expected, enabled: false})
    expect(config.parse({...defaults, confirmLive: true})).toEqual({...expected, enabled: true, confirmLive: true})
  })

  it('首次配置和更换网关或商户时必须提供新密钥，拒绝示例、短密钥和写入日志的密钥', () => {
    const form = {...defaults, confirmLive: true}
    const first = epusdtInput({...saved, hasSecret: false, gatewayUrl: '', pid: '', enabled: false})
    for (const key of ['', 'epusdt_secret_key', 'x'.repeat(15), 'x'.repeat(513), secretKey + ' ', secretKey + '\n']) {
      expect(first.safeParse({...form, secretKey: key}).success).toBe(false)
    }
    for (const patch of [{pid: 'merchant-2'}, {gatewayUrl: 'https://other.example.test'}]) {
      expect(config.safeParse({...form, ...patch}).success).toBe(false)
      expect(config.parse({...form, ...patch, secretKey})).toMatchObject({...patch, secretKey})
    }
    for (const patch of [{reason: '错误粘贴' + secretKey}, {pid: 'shop-' + secretKey}, {pid: '../bad'}, {reason: ' '}]) {
      expect(config.safeParse({...form, secretKey, ...patch}).success).toBe(false)
    }
  })

  it('网关只接受 HTTPS 源地址', () => {
    const form = {...defaults, confirmLive: true, secretKey}
    expect(config.parse({...form, gatewayUrl: origin + ':443/'}).gatewayUrl).toBe(origin)
    for (const gatewayUrl of ['', 'http://pay.example.test', 'https://user@pay.example.test', origin + '/api',
      origin + '?merchant=test', origin + '#test', origin + '/..', origin + ':8080:443']) {
      expect(config.safeParse({...form, gatewayUrl}).success).toBe(false)
    }
  })
})

describe('EPUSDT 正式支付', () => {
  const site = {epusdtLive: true, epusdtOrigin: origin}
  const now = Date.parse('2030-01-01T00:00:00Z')
  const order = {status: 'pending', payBefore: '2030-01-01T00:01:00Z', amountMinor: '2', currency: 'CNY',
    reviewPending: 0, reviewReturned: 0}
  const attempt = {...order, epusdtAttempt: true, paymentLive: true}

  it('仅在已配置网关且订单超过 1 分、可用正式支付时展示', () => {
    for (const disabled of [{}, {epusdtLive: true}, {...site, epusdtLive: false}]) {
      expect(channelName(disabled)).toBe('')
      expect(checkoutActions(order, disabled, now).epusdt).toBe(false)
    }
    expect(channelName(site, 'USD', '2')).toBe('')
    expect(channelName(site, 'CNY', '1')).toBe('')
    expect(channelName(site, 'CNY', '2')).toBe('EPUSDT 正式支付')
    expect(hasLiveChannel(site, '1')).toBe(false)
    expect(checkoutActions({...order, amountMinor: '1'}, site, now).epusdt).toBe(false)
    expect(checkoutActions({...order, targetLive: false}, site, now).epusdt).toBe(false)
    expect(checkoutActions({...order, targetLive: true}, site, now).epusdt).toBe(true)
  })

  it('首次发起至少剩余一分钟，原单只可沿用原渠道，停用或订单关闭后仍能查看付款状态', () => {
    const all = {...site, alipayLive: true, stripeLive: true}
    expect(checkoutActions(order, all, now - 30 * 60_000)).toMatchObject({checkout: true, stripe: true, epusdt: true})
    expect(checkoutActions(order, site, now + 1)).toMatchObject({epusdt: false, closing: true})
    expect(checkoutActions(attempt, all, now + 1)).toMatchObject({checkout: false, stripe: false, epusdt: true, check: true})
    expect(checkoutActions(attempt, all, now + 60_000)).toMatchObject({epusdt: false, check: true})
    expect(checkoutActions(attempt, {}, now)).toMatchObject({epusdt: false, check: true})
    for (const patch of [{alipayAttempt: true}, {stripeAttempt: true}]) {
      expect(checkoutActions({...attempt, ...patch}, all, now)).toEqual({})
      expect(checkoutActions({...order, ...patch, paymentLive: true}, all, now).epusdt).toBe(false)
    }
    for (const status of ['cancelled', 'expired']) {
      expect(checkoutActions({...attempt, status}, {}, now)).toEqual({check: true})
    }
    for (const patch of [{reviewPending: 1}, {reviewReturned: 1}, {gifted: true}, {legacyPayment: true},
      {xuiDelivery: true}, {currency: 'USD'}, {status: 'paid'}]) {
      expect(checkoutActions({...attempt, ...patch}, all, now)).toEqual({})
    }
  })

  it('校验用户确认、渠道、环境、有效期、网关和交易路径，拒绝二维码及任意跳转', () => {
    const url = origin + '/pay/checkout-counter/payment_1-2'
    const result = {method: 'epusdt', live: true, url, expiresAt: order.payBefore} as const
    const dest = checkoutDestination
    expect(dest('epusdt', result, order.payBefore, now, true, origin)).toBe(url)
    expect(() => dest('epusdt', result, order.payBefore, now, true)).toThrow('阻止跳转')
    expect(() => dest('epusdt', {...result, live: false}, order.payBefore, now, false, origin)).toThrow()
    for (const patch of [{method: undefined}, {live: false}, {qrCode: url}, {expiresAt: undefined},
      {expiresAt: '2030-01-01T00:00:00Z'}]) {
      expect(() => dest('epusdt', {...result, ...patch}, order.payBefore, now, true, origin)).toThrow()
    }
    for (const bad of [url.replace('https:', 'http:'), url.replace(origin, origin + '.invalid'), url.replace('https://', 'https://user@'),
      url.replace('/pay/', '/fake/../pay/'), url.replace('/pay/', '/PAY/'), url + '#', url + '?redirect=other', url + '/extra',
      url + '%2f', url + '\n', url + 'x'.repeat(64), 'javascript:void(0)']) {
      expect(() => dest('epusdt', {...result, url: bad}, order.payBefore, now, true, origin)).toThrow('已阻止跳转')
    }
  })

  it('只接受唯一渠道与订单号，忽略回跳中的金额和支付状态', () => {
    const params = 'epusdt=return&order=example'
    expect(checkoutReturn(new URLSearchParams(params + '&status=2&amount=999&trade_id=fake')))
      .toEqual({gateway: 'epusdt', id: 'example'})
    for (const extra of ['&stripe=return', '&alipay=return', '&epusdt=return', '&order=other', '/other']) {
      expect(checkoutReturn(new URLSearchParams(params + extra))).toBeUndefined()
    }
  })
})
