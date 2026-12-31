// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { describe, expect, it } from 'vitest'
import { alipayDefaults, alipayInput } from './alipay-input'
import { checkoutReturn, checkoutActions, checkoutDestination, alipayURL } from './checkout'

describe('支付宝渠道配置', () => {
  const saved = {revision: 3, enabled: true, appId: '123', sellerId: '456', hasKeys: true, notifyUrl: '', returnUrl: ''}
  const defaults = {...alipayDefaults(saved), reason: ' 停用渠道 ', enabled: false}
  const config = alipayInput(saved)

  it('保留原密钥时不提交任何密钥或回调地址', () => {
    expect(config.parse(defaults)).toEqual({appId: '123', sellerId: '456', reason: '停用渠道', enabled: false,
      sandbox: true, revision: 3})
    expect(config.safeParse({...defaults, reason: ' '}).success).toBe(false)
  })
  it('保留编辑时的多行输入，提交时统一处理 PEM 与换行的 Base64', () => {
    const privateKey = ['-----BEGIN RSA PRIVATE KEY-----', '  YWJj', 'ZA==', '-----END RSA PRIVATE KEY-----'].join('\r\n')
    const alipayPublicKey = 'ZGVm\n  Zw==\n'
    const input = {...defaults, privateKey, alipayPublicKey}
    expect(config.parse(input)).toMatchObject({privateKey: 'YWJjZA==', alipayPublicKey: 'ZGVmZw=='})
    expect(input).toMatchObject({privateKey, alipayPublicKey})
  })
  it('切换时不沿用其他环境的编号或密钥，重新启用生产收款也要明确确认', () => {
    const first = alipayDefaults(saved, false)
    expect(first).toMatchObject({sandbox: false, appId: '', sellerId: '', privateKey: '', alipayPublicKey: '', confirmLive: false})
    const activate = {...defaults, sandbox: false, enabled: true, confirmLive: true}
    expect(config.safeParse(activate).success).toBe(false)
    const configured = {...saved, alternate: {appId: '111', sellerId: '222', hasKeys: true}}
    const live = {...alipayDefaults(configured, false), reason: '配置生产应用'}
    const both = alipayInput(configured)
    expect(both.safeParse(live).success).toBe(false)
    expect(both.parse({...live, enabled: false})).not.toHaveProperty('confirmLive')
    expect(both.parse({...live, confirmLive: true})).toEqual({enabled: true, sandbox: false,
      appId: '111', sellerId: '222', reason: '配置生产应用', revision: 3, confirmLive: true})
    expect(both.safeParse(activate).success).toBe(false)
    expect(both.parse({...defaults, confirmLive: true})).not.toHaveProperty('confirmLive')
  })
  it('首次配置、更换应用或卖家、轮换密钥时必须同时提供两项密钥', () => {
    expect(alipayInput({...saved, hasKeys: false}).safeParse({...defaults, enabled: true}).success).toBe(false)
    for (const patch of [{appId: '234'}, {sellerId: '567'}, {privateKey: 'sample'}, {alipayPublicKey: 'sample'}]) {
      expect(config.safeParse({...defaults, ...patch}).success).toBe(false)
    }
    const keys = {privateKey: '-----BEGIN PRIVATE KEY-----example-----END PRIVATE KEY-----', alipayPublicKey: 'sample'}
    expect(config.parse({...defaults, ...keys, sellerId: '987'})).toMatchObject({privateKey: 'example', alipayPublicKey: 'sample'})
    expect(config.safeParse({...defaults, ...keys, sellerId: '-1'}).success).toBe(false)
    expect(config.safeParse({...defaults, ...keys, appId: '1'.repeat(33)}).success).toBe(false)
  })
})

describe('支付宝沙箱订单', () => {
  const site = {alipaySandbox: true}
  const now = Date.parse('2030-01-01T00:00:00Z')
  const order = {status: 'pending', payBefore: '2030-01-01T00:01:00Z', amountMinor: '1', currency: 'CNY',
    reviewPending: 0, reviewReturned: 0}
  it('默认关闭，过期前最后一分钟和渠道停用后仅可查询已有交易', () => {
    expect(checkoutActions(order, undefined, now)).toMatchObject({checkout: false, check: false})
    expect(checkoutActions(order, site, now)).toMatchObject({checkout: true, check: false})
    const attempted = {...order, alipayAttempt: true}
    expect(checkoutActions(attempted, {}, now)).toMatchObject({checkout: false, check: true})
    expect(checkoutActions(attempted, site, now + 1)).toMatchObject({checkout: false, check: true})
    expect(checkoutActions(attempted, site, now + 60_000)).toMatchObject({checkout: false, check: true})
    for (const status of ['expired', 'cancelled']) {
      expect(checkoutActions({...attempted, status}, {}, now)).toEqual({check: true})
      expect(checkoutActions({...order, status}, site, now)).toEqual({check: false})
    }
  })
  it('跳过不符合条件的订单', () => {
    for (const patch of [{status: 'paid'}, {status: 'delivered'}, {reviewReturned: 1}, {currency: 'USD'}, {amountMinor: '0'},
      {amountMinor: '-1'}, {amountMinor: '10000000001'}, {xuiDelivery: true}, {legacyPayment: true}, {gifted: true}, {reviewPending: 1}]) {
      expect(checkoutActions({...order, ...patch, alipayAttempt: true}, site, now)).toEqual({})
    }
  })
  it('仅允许固定 HTTPS 沙箱网关，不转发到正式环境或任意域名', () => {
    const gateway = 'https://openapi-sandbox.dl.alipaydev.com/gateway.do?example=test'
    expect(alipayURL(gateway)).toBe(gateway)
    for (const url of [gateway.replace('https', 'http'), gateway.replace('.com/', '.com.example.org/'),
      gateway.replace('.com/', '.com@example.org/'), gateway.replace('.do?', '.do/other?'), gateway + '#hash',
      'https://openapi.alipay.com/gateway.do?example=test', '/orders', 'javascript:void(0)']) {
      expect(() => alipayURL(url)).toThrow('阻止跳转')
    }
  })
  it('两个网站入口都校验沙箱地址，旧版响应只适用于电脑网站', () => {
    const url = 'https://openapi-sandbox.dl.alipaydev.com/gateway.do?example=test'
    for (const method of ['desktop', 'wap'] as const) {
      expect(checkoutDestination(method, {method, url}, order.payBefore, now)).toBe(url)
      expect(() => checkoutDestination(method, {method, url}, order.payBefore, now + 60000)).toThrow('支付链接已过期')
      for (const patch of [{url: '/orders'}, {url: url + '\n'}, {url: undefined}, {qrCode: 'test'}]) {
        expect(() => checkoutDestination(method, {method, url, ...patch}, order.payBefore, now)).toThrow()
      }
    }
    expect(checkoutDestination('desktop', {url}, order.payBefore, now)).toBe(url)
    expect(() => checkoutDestination('wap', {url}, order.payBefore, now)).toThrow()
    expect(() => checkoutDestination('wap', {method: 'desktop', url}, order.payBefore, now)).toThrow()
    expect(() => checkoutDestination('qr', {method: 'desktop', url}, order.payBefore, now)).toThrow()
  })
  it('二维码保留原始内容，取最早的支付期限，拒绝失效或不完整的响应', () => {
    const qrCode = 'https://example.test/pay?a=1%2B2&b=3'
    const result = {method: 'qr', qrCode, expiresAt: '2030-01-01T00:00:15Z'} as const
    expect(checkoutDestination('qr', result, order.payBefore, now)).toEqual({qrCode, expiresAt: now + 15000})
    expect(checkoutDestination('qr', {...result, expiresAt: '2030-01-01T01:00:00Z'}, order.payBefore, now))
      .toEqual({qrCode, expiresAt: now + 60000})
    expect(() => checkoutDestination('qr', result, order.payBefore, now + 15000)).toThrow('二维码已过期')
    for (const patch of [{method: undefined}, {url: qrCode}, {qrCode: undefined}, {qrCode: ''}, {qrCode: ' '},
      {qrCode: 'test\n'}, {qrCode: '\ud800'}, {qrCode: '码'.repeat(700)}, {expiresAt: 'invalid'}, {expiresAt: undefined}]) {
      expect(() => checkoutDestination('qr', {...result, ...patch}, order.payBefore, now)).toThrow('信息异常')
    }
  })
  it('只从回跳地址提取唯一订单编号，忽略支付状态和交易金额', () => {
    expect(checkoutReturn(new URLSearchParams('alipay=return&order=test-1&trade_status=TRADE_SUCCESS')))
      .toEqual({gateway: 'alipay', id: 'test-1'})
    for (const search of ['order=test-1', 'alipay=return&order=../other', 'alipay=return&order=a&order=b',
      'alipay=return&order=1&alipay=return', 'alipay=return&out_trade_no=test-1']) {
      expect(checkoutReturn(new URLSearchParams(search))).toBeUndefined()
    }
  })
})
