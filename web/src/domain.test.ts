// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { describe, expect, it } from 'vitest'
import { canGrant, dateTime, formatGB, fullLink, money, orderSource, paymentCheckText, usage } from './domain'
import { credentials, setupCredentials } from './credentials'

describe('权益与成交显示', () => {
  it('查单结果区分待重试、人工核实和查单结束，均不代表已收款', () => {
    expect(paymentCheckText({state: 'pending', attempts: 0})).toBe('等待首次查单')
    expect(paymentCheckText({state: 'checking', attempts: 1})).toBe('正在查单')
    expect(paymentCheckText({state: 'unconfirmed', attempts: 1})).toBe('暂未确认付款')
    expect(paymentCheckText({state: 'retrying', attempts: 2})).toContain('等待重试')
    expect(paymentCheckText({state: 'attention', attempts: 3})).toContain('待人工核实')
    expect(paymentCheckText({state: 'finished', attempts: 4})).toContain('未确认付款')
  })
  it('只可对待处理订单赠送权益，原测试订阅需要主控可用', () => {
    const order = {status: 'pending', ownerId: 'owner', reviewPending: 0}
    expect(canGrant(order)).toBe(true)
    expect(canGrant({...order, ownerId: ''})).toBe(false)
    expect(canGrant({...order, gifted: true})).toBe(false)
    expect(canGrant({...order, legacyPayment: true})).toBe(false)
    expect(canGrant({...order, alipayAttempt: true})).toBe(false)
    expect(canGrant({...order, stripeAttempt: true})).toBe(false)
    expect(canGrant({...order, epusdtAttempt: true})).toBe(false)
    expect(canGrant({...order, reviewPending: 1})).toBe(false)
    expect(canGrant({...order, xuiDelivery: true})).toBe(false)
    expect(canGrant({...order, xuiDelivery: true, xuiTestPanel: ' '})).toBe(false)
    expect(canGrant({...order, xuiDelivery: true, xuiTestPanel: '测试'})).toBe(true)
    expect(canGrant({...order, autoDelivery: true})).toBe(false)
    expect(canGrant({...order, autoDelivery: true, xuiDelivery: true})).toBe(true)
    expect(canGrant({...order, autoDelivery: true, xuiDelivery: true, stripeAttempt: true})).toBe(false)
    expect(canGrant({...order, autoDelivery: true, xuiDelivery: true, xuiTestPanel: '测试'})).toBe(false)
    for (const status of ['delivered', 'paid', 'processing', 'cancelled', 'expired', 'review']) {
      expect(canGrant({...order, status, xuiTestPanel: '测试'})).toBe(false)
    }
  })
  it('赠送权益和历史模拟订单独立标记', () => {
    expect(orderSource({gifted: true})).toBe('管理员赠送')
    expect(orderSource({legacyPayment: true})).toBe('历史模拟订单')
    expect(orderSource({alipayAttempt: true})).toBe('支付宝沙箱')
    expect(orderSource({stripeAttempt: true})).toBe('Stripe 沙箱')
    expect(orderSource({epusdtAttempt: true, paymentLive: true})).toBe('EPUSDT 正式支付')
    expect(orderSource({})).toBe('')
  })
  it('订单进度精确到秒，其余时间保持原有分钟精度', () => {
    const value = '2026-12-01T01:02:03Z'
    expect(dateTime(value, true)).toBe(dateTime(value) + ':03')
    expect(dateTime('', true)).toBe('待确认')
  })
  it('按 1024 进制显示 GiB，不改写额度', () => {
    expect(usage('37580963840', '236223201280').remaining).toBe('185 GiB')
    expect(usage('4000', '1024')).toEqual({ remaining: '0 GiB', percent: 100 })
    expect(formatGB('1')).toBe('< 0.01 GiB')
    expect(formatGB('536870912')).toBe('0.5 GiB')
  })
  it('保留大于安全整数的最小货币单位', () => {
    expect(money('9007199254740993', 'CNY')).toBe('¥90071992547409.93')
    expect(money('500', 'CNY')).toBe('¥5.00')
  })
  it('校验 8 字符与 72 字节，不裁剪密码', () => {
    const valid = (password: string) => credentials.safeParse({ email: 'mail@example.org', password }).success
    expect(valid('1234567')).toBe(false)
    expect(valid('12345678')).toBe(true)
    expect(valid('山'.repeat(24))).toBe(true)
    expect(valid('山'.repeat(25))).toBe(false)
  })
  it('首次安装复用账号规则，逐字确认密码并保留令牌原值', () => {
    const password = '山'.repeat(8)
    const input = {email: 'first@example.org', password, confirmPassword: password}
    expect(setupCredentials.safeParse(input).success).toBe(true)
    expect(setupCredentials.safeParse({...input, confirmPassword: password + ' '}).success).toBe(false)
    expect(setupCredentials.safeParse({...input, token: ''}).success).toBe(false)
    expect(setupCredentials.parse({...input, token: ' example '}).token).toBe(' example ')
  })
  it('订阅链接只接受本站下载路径', () => {
    expect(fullLink('/sub/demo', 'https://local.test')).toBe('https://local.test/sub/demo')
    expect(() => fullLink('//other.test/sub/demo', 'https://local.test')).toThrow()
    expect(() => fullLink('/api/orders', 'https://local.test')).toThrow()
  })
})
