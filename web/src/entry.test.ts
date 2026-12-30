// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { describe, expect, it } from 'vitest'
import { allowedRole } from './entry'

describe('入口权限', () => {
  it('管理后台仅允许管理员和客服', () => {
    for (const role of ['admin', 'support']) expect(allowedRole(role, true)).toBe(true)
    for (const role of ['user', '', 'unknown']) expect(allowedRole(role, true)).toBe(false)
  })

  it('订阅中心仅允许普通用户和客服', () => {
    for (const role of ['user', 'support']) expect(allowedRole(role, false)).toBe(true)
    for (const role of ['admin', '', 'unknown']) expect(allowedRole(role, false)).toBe(false)
  })
})
