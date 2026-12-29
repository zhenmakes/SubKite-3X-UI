// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { describe, expect, it } from 'vitest'
import { dateTime, formatGB, fullLink, money, usage } from './domain'
import { credentials, setupCredentials } from './credentials'

describe('权益与成交显示', () => {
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
