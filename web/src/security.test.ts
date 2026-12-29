// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { describe, expect, it } from 'vitest'
import { changePassword } from './credentials'
import { sessionRefreshDelay } from './domain'
import { notificationText } from './notification-text'

describe('账户安全', () => {
  const currentPassword = ' 旧密码不裁剪  '
  const valid = (newPassword: string) => ({currentPassword, newPassword, confirmPassword: newPassword})

  it('沿用注册密码的字符与字节限制，提交原始内容且排除确认字段', () => {
    for (const value of ['1234567', '界'.repeat(25), '🌈'.repeat(19)]) {
      expect(changePassword.safeParse(valid(value)).success).toBe(false)
    }
    for (const newPassword of ['12345678', '界'.repeat(24), '🌈'.repeat(8), currentPassword + ' ']) {
      expect(changePassword.parse(valid(newPassword))).toEqual({currentPassword, newPassword})
    }
  })

  it('拒绝当前密码不合法、两次新密码不一致及重复使用当前密码', () => {
    const fields = valid('updated-password')
    for (const input of [{...fields, currentPassword: ''}, {...fields, confirmPassword: fields.newPassword + ' '},
      valid(currentPassword)]) {
      expect(changePassword.safeParse(input).success).toBe(false)
    }
    expect(notificationText('account.password').resource).toBe('security')
  })

  it('在最近会话到期后刷新，忽略无效和过期时间，远端退出也能定期检查', () => {
    const now = Date.parse('2026-12-29T08:00:00Z')
    const session = (ms: number) => ({expiresAt: new Date(now + ms).toISOString()})
    expect(sessionRefreshDelay([], now)).toBe(60_000)
    expect(sessionRefreshDelay([session(180_000), session(9_000), session(-1), {expiresAt: ''}], now)).toBe(9_500)
    expect(sessionRefreshDelay([session(100)], now)).toBe(1000)
    expect(sessionRefreshDelay([session(5 * 24 * 3600_000)], now)).toBe(60_000)
  })
})
