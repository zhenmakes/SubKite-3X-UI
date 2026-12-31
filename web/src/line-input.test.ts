// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { describe, expect, it } from 'vitest'
import type { AdminLine } from './api/client'
import { lineInput } from './line-input'
import { canPublish, planDefaults, planInput } from './plan-input'

const existing: AdminLine = {
  code: 'OLD', name: '原线路', enabled: false, panelId: 'panel', panelName: '主控',
  inboundId: 6, revision: 4, planCount: 1, activePlanCount: 0,
}
const values = {
  code: 'EDGE_2-A', name: '  新线路 ', enabled: true, panelId: 'panel', inboundId: '2147483647', reason: ' 新建线路 ',
}

describe('线路表单', () => {
  it('验证唯一代码、名称、主控入站和操作原因', () => {
    const schema = lineInput([existing])
    for (const code of ['OLD', 'A', '0A', 'ab', 'A B', 'A/'.repeat(2), 'A'.repeat(25), 'ALL', 'DIRECT', 'PROXY', 'REJECT']) {
      expect(schema.safeParse({...values, code}).success).toBe(false)
    }
    for (const name of [' ', '一'.repeat(49), '原线路', '换\n行']) {
      expect(schema.safeParse({...values, name}).success).toBe(false)
    }
    for (const inboundId of ['', '0', '-1', '0.1', '1e3', '6', '2147483648']) {
      expect(schema.safeParse({...values, inboundId}).success).toBe(false)
    }
    expect(schema.safeParse({...values, reason: '短'}).success).toBe(false)
    expect(schema.safeParse({...values, reason: '长'.repeat(301)}).success).toBe(false)
    expect(schema.parse(values)).toEqual({...values, name: '新线路', reason: '新建线路', inboundId: 2147483647, revision: 0})
  })
  it('保留自身的名称、入站和修订号，切回纯模拟时清除旧入站', () => {
    const schema = lineInput([existing], existing)
    const edit = {...values, code: 'OLD', name: '原线路', inboundId: '6'}
    expect(schema.parse(edit)).toMatchObject({revision: 4, inboundId: 6})
    expect(schema.safeParse(values).success).toBe(false)
    expect(schema.parse({...edit, panelId: ''})).toMatchObject({revision: 4, panelId: '', inboundId: 0})
  })
})

describe('套餐线路', () => {
  it('按原有默认顺序预选启用线路，在无默认线路时仍可选用其他线路', () => {
    const lines = ['US', 'NEXT', 'JP'].map(code => ({...existing, code, enabled: true}))
    expect(planDefaults(undefined, lines).lineCodes).toEqual(['JP', 'US'])
    lines[2].enabled = false
    expect(planDefaults(undefined, lines).lineCodes).toEqual(['US'])
    lines[0].enabled = false
    expect(planDefaults(undefined, lines).lineCodes).toEqual(['NEXT'])
    expect(canPublish(['NEXT'], lines)).toBe(true)
    expect(canPublish(['JP', 'NEXT'], lines)).toBe(false)
    expect(canPublish(['MISSING'], lines)).toBe(false)
    expect(canPublish([], lines)).toBe(false)
  })
  it('允许恰好 16 条线路，保留选择顺序', () => {
    const codes = Array.from({length: 16}, (_, i) => 'L' + (16 - i))
    expect(planInput.parse({...planDefaults(), lineCodes: codes, name: '多线套餐', priceMinor: '15',
      quotaBytes: '80', topupMinor: '1', topupBytes: '5', reason: '测试选线'}).lineCodes).toEqual(codes)
  })
})
