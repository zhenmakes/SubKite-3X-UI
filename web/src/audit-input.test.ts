// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { describe, expect, it } from 'vitest'
import { actionNames, auditInput, emptyFilters } from './audit-input'

describe('审计筛选', () => {
  it('无筛选只提交空对象，保留普通文本和精确游标', () => {
    expect(auditInput({...emptyFilters, query: '  ', subject: ' '}).body).toEqual({})
    const action = 'subscription.link_revoked'
    expect(actionNames[action]).toBe('撤销订阅链接')
    const before = '9007199254740993'
    const body = auditInput({...emptyFilters, query: '  A%_B  ', subject: '  test ', action}, before).body
    expect(body).toEqual({query: 'A%_B', subject: 'test', action, before})
  })

  it('按字符数校验搜索词和对象编号，不发送截断或无效的筛选', () => {
    const query = '🔐'.repeat(128)
    expect(auditInput({...emptyFilters, query: ' ' + query + ' '}).body?.query).toBe(query)
    expect(auditInput({...emptyFilters, query: query + 'a'}).error).toContain('128')
    expect(auditInput({...emptyFilters, subject: query + 'a'}).body).toBeUndefined()
  })

  it('本地日期含结束日，按下一日零点换算，拒绝非法和倒置的日期', () => {
    expect(auditInput({...emptyFilters, start: '2024-02-29', end: '2024-02-29'}).body).toEqual({
      from: new Date(2024, 1, 29).toISOString(), until: new Date(2024, 2, 1).toISOString(),
    })
    expect(auditInput({...emptyFilters, end: '2024-12-31'}).body).toEqual({until: new Date(2025, 0, 1).toISOString()})
    expect(auditInput({...emptyFilters, end: '2026-02-29'}).error).toBeTruthy()
    expect(auditInput({...emptyFilters, start: '2025-12-01', end: '2025-11-30'}).error).toBeTruthy()
  })
})
