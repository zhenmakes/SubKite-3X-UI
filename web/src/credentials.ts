// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { z } from 'zod'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'

const bytes = (v: string) => new TextEncoder().encode(v).length

export const credentials = z.object({
  email: z.string().trim().email('请输入有效的邮箱地址')
    .refine(v => bytes(v) <= 254 && bytes(v.split('@')[0]) <= 64, '邮箱地址过长'),
  password: z.string()
    .refine(v => [...v].length >= 8, '密码至少需要 8 个字符')
    .refine(v => bytes(v) <= 72, '密码不能超过 72 个字节'),
})

export function useCredentials() {
  return useForm<z.infer<typeof credentials>>({resolver: zodResolver(credentials)})
}

export const setupCredentials = credentials.extend({
  confirmPassword: z.string(),
  token: z.string().min(1, '请输入安装令牌').optional(),
}).refine(data => data.password === data.confirmPassword, {
  path: ['confirmPassword'], message: '两次输入的密码不一致',
})

export const changePassword = z.object({
  currentPassword: credentials.shape.password,
  newPassword: credentials.shape.password,
  confirmPassword: z.string(),
}).refine(data => data.currentPassword !== data.newPassword, {
  path: ['newPassword'], message: '新密码不能与当前密码相同',
}).refine(data => data.newPassword === data.confirmPassword, {
  path: ['confirmPassword'], message: '两次输入的新密码不一致',
}).transform(({currentPassword, newPassword}) => ({currentPassword, newPassword}))
