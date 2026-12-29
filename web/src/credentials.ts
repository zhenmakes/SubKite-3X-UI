// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { z } from 'zod'

const bytes = (v: string) => new TextEncoder().encode(v).length

export const credentials = z.object({
  email: z.string().trim().email('请输入有效的邮箱地址')
    .refine(v => bytes(v) <= 254 && bytes(v.split('@')[0]) <= 64, '邮箱地址过长'),
  password: z.string()
    .refine(v => [...v].length >= 8, '密码至少需要 8 个字符')
    .refine(v => bytes(v) <= 72, '密码不能超过 72 个字节'),
})

export const setupCredentials = credentials.extend({
  confirmPassword: z.string(),
  token: z.string().min(1, '请输入安装令牌').optional(),
}).refine(data => data.password === data.confirmPassword, {
  path: ['confirmPassword'], message: '两次输入的密码不一致',
})
