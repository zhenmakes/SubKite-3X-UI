// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { describe, expect, it } from 'vitest'
import { panelInput } from './panel-input'

const form = {name: ' 测试面板 ', baseUrl: 'https://panel.example.test/admin/', token: 'x'.repeat(32),
  enabled: true, reason: ' 添加面板 '}
const create = panelInput(0)
const edit = panelInput(3)

describe('面板配置', () => {
  it('校验面板地址、显示名与修改原因', () => {
    expect(create.parse(form)).toEqual({...form, name: '测试面板', reason: '添加面板', revision: 0})
    for (const baseUrl of ['', 'http://panel.example.test', 'https://a:b@example.test', 'https://example.test/panel/api/',
      'https://localhost', 'https://host.test/../admin', 'https://host.test/%20', 'https://host.test//admin',
      'https://host.test/prefix/panel/api/server/status', 'https://host.test/?a=1', 'https://host.test/#fragment']) {
      expect(create.safeParse({...form, baseUrl}).success).toBe(false)
    }
    for (const invalid of [{name: ' '}, {name: '测'.repeat(49)}, {reason: ' '}, {reason: 'a'.repeat(301)}]) {
      expect(create.safeParse({...form, ...invalid}).success).toBe(false)
    }
  })

  it('编辑时留空保留，单独更换令牌，更新地址须重填令牌', () => {
    const change = {...form, baseUrl: '', token: '', enabled: false}
    expect(edit.parse(change)).toEqual({name: '测试面板', enabled: false, revision: 3, reason: '添加面板'})
    expect(edit.parse({...change, token: form.token}).token).toBe(form.token)
    expect(edit.safeParse({...form, token: ''}).success).toBe(false)
  })

  it('检查令牌格式并避免在名称或审计原因中重复提交凭据', () => {
    for (const token of ['', 'x'.repeat(15), 'a'.repeat(513), 'Bearer ' + form.token, form.token + '\t']) {
      expect(create.safeParse({...form, token}).success).toBe(false)
    }
    expect(create.safeParse({...form, name: form.token}).success).toBe(false)
    expect(create.safeParse({...form, reason: '添加令牌 ' + form.token}).success).toBe(false)
  })
})
