// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { describe, expect, it } from 'vitest'
import { canPublish, planDefaults, planInput } from './plan-input'

const values = {
  name: ' 周末套餐 ', days: '14', priceMinor: '23.70', quotaBytes: '80',
  topupMinor: '0.01', topupBytes: '9', active: true, autoDelivery: false, lineCodes: ['WEST', 'EAST'], reason: '新建测试套餐',
}

describe('管理后台套餐校验', () => {
  it('自动交付要求所选线路均可用且均具备自动交付资格', () => {
    const line = {code: 'A1', name: '线路 A', enabled: true, panelId: 'panel', panelName: '主控',
      inboundId: 1, revision: 1, planCount: 0, activePlanCount: 0, autoDelivery: true}
    const lines = [line, {...line, code: 'A2', autoDelivery: false}]
    expect(canPublish(['A1'], lines, true)).toBe(true)
    expect(canPublish(['A1', 'A2'], lines, true)).toBe(false)
    expect(canPublish(['A1', 'A2'], lines)).toBe(true)
    expect(canPublish(['A1'], [{...line, enabled: false}], true)).toBe(false)
    expect(canPublish([], lines, true)).toBe(false)
  })
  it('元、GiB 与最小单位之间精确往返，不覆盖上架状态', () => {
    const body = planInput.parse(values)
    expect(body).toMatchObject({
      name: '周末套餐', days: 14, priceMinor: '2370', quotaBytes: '85899345920',
      topupMinor: '1', topupBytes: '9663676416', active: true,
    })
    const editing = planDefaults({...body, id: 'example', revision: '1', lines: [], currency: 'CNY'})
    expect(editing).toEqual({...values, name: '周末套餐', reason: ''})
    expect(planDefaults().active).toBe(false)
    expect(planDefaults().autoDelivery).toBe(false)
    expect(planInput.parse({...values, autoDelivery: true}).autoDelivery).toBe(true)
  })
  it('拒绝空白、分数流量、超限天数和金额，不自动舍入', () => {
    for (const override of [
      {name: '  '}, {days: '0'}, {days: '3661'}, {priceMinor: '0.00'}, {priceMinor: '0.001'},
      {topupMinor: '1e2'}, {priceMinor: '1000000'}, {quotaBytes: '半'}, {quotaBytes: '2.5'},
      {topupBytes: '0'}, {topupBytes: '1048577'}, {reason: ' X '},
      {lineCodes: []}, {lineCodes: ['A1', 'A1']}, {lineCodes: Array.from({length: 17}, (_, i) => 'L' + i)},
    ]) expect(planInput.safeParse({...values, ...override}).success).toBe(false)
  })
})
