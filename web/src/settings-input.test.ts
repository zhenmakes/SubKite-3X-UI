// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { describe, expect, it } from 'vitest'
import type { AdminSettings } from './api/client'
import { settingsDefaults, settingsInput } from './settings-input'

const legacy = {
  siteName: 'SubKite', logoUrl: '', registrationEnabled: true, revision: 3,
  smtp: {enabled: true, host: 'smtp.example.org', port: 587, tlsMode: 'starttls',
    fromAddress: 'mail@example.org', username: 'sender', hasPassword: true},
} satisfies Omit<AdminSettings, 'orderingPaused'>
const saved: AdminSettings = {...legacy, orderingPaused: false}
const form = {...settingsDefaults(saved), reason: ' 修改站点 '}
const schema = settingsInput(saved)

describe('系统设置', () => {
  it('旧设置默认不启用验证码或找回，启用任意一项均需 SMTP', () => {
    expect(schema.parse(form)).toMatchObject({verifyRegistration: false, passwordRecovery: false})
    for (const key of ['verifyRegistration', 'passwordRecovery']) {
      const enabled = {...form, [key]: true}
      expect(schema.parse(enabled)).toMatchObject({[key]: true})
      expect(schema.safeParse({...enabled, smtp: {...form.smtp, enabled: false}}).success).toBe(false)
    }
  })

  it('旧设置默认允许下单，暂停和恢复都明确提交开关值', () => {
    expect(settingsDefaults(legacy).orderingPaused).toBe(false)
    expect(schema.parse(form).orderingPaused).toBe(false)
    expect(schema.parse({...form, orderingPaused: true})).toMatchObject({
      orderingPaused: true, registrationEnabled: true, revision: saved.revision,
    })
    const paused = {...saved, orderingPaused: true}
    const current = {...settingsDefaults(paused), reason: '恢复下单'}
    expect(current.orderingPaused).toBe(true)
    expect(settingsInput(paused).parse({...current, orderingPaused: false}).orderingPaused).toBe(false)
    expect(schema.safeParse({...form, orderingPaused: 'false'}).success).toBe(false)
  })

  it('保留、替换、清除密码三种请求互斥，不提交只读标记', () => {
    const result = schema.parse(form)
    expect(result.reason).toBe('修改站点')
    expect(result.revision).toBe(saved.revision)
    expect(result.smtp.port).toBe(587)
    expect(result.smtp).not.toHaveProperty('password')
    expect(result.smtp).not.toHaveProperty('clearPassword')
    expect(result.smtp).not.toHaveProperty('hasPassword')
    const clear = {...form.smtp, clearPassword: true, username: ''}
    expect(schema.parse({...form, smtp: clear}).smtp.clearPassword).toBe(true)
    const password = '  test  '
    expect(schema.parse({...form, smtp: {...form.smtp, password}}).smtp.password).toBe(password)
    expect(schema.safeParse({...form, smtp: {...clear, password}}).success).toBe(false)
  })

  it('切换凭据对应的服务器或用户时必须处理旧密码', () => {
    for (const change of [{host: 'smtp.example.net'}, {port: '465'}, {tlsMode: 'tls'}, {username: 'other'}]) {
      const smtp = {...form.smtp, ...change}
      expect(schema.safeParse({...form, smtp}).success).toBe(false)
      expect(schema.safeParse({...form, smtp: {...smtp, password: 'test'}}).success).toBe(true)
    }
    for (const invalid of [{port: '0'}, {port: '65536'}, {host: ''}, {fromAddress: 'bad'}, {password: 'a'.repeat(1025)}]) {
      expect(schema.safeParse({...form, smtp: {...form.smtp, ...invalid}}).success).toBe(false)
    }
  })

  it('检查站点名称、修改原因与 Logo 来源', () => {
    for (const siteName of ['', ' '.repeat(2), '站'.repeat(49)]) {
      expect(schema.safeParse({...form, siteName}).success).toBe(false)
    }
    expect(schema.safeParse({...form, reason: ' '}).success).toBe(false)
    for (const logoUrl of ['http://example.org', 'javascript:alert(1)', '//example.org/icon', 'https://a:b@example.org', '/icon#x']) {
      expect(schema.safeParse({...form, logoUrl}).success).toBe(false)
    }
    for (const logoUrl of ['', '/assets/icon.png', 'https://cdn.example.org/logo.svg']) {
      expect(schema.safeParse({...form, logoUrl}).success).toBe(true)
    }
  })
})
