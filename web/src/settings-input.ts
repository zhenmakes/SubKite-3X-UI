// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { z } from 'zod'
import type { AdminSettings, UpdateSettingsRequest } from './api/client'
import { reasonInput } from './plan-input'

function validLogo(value: string) {
  if (!value) return true
  if (value.length > 1024 || /[\s\\#\p{Cc}]/u.test(value)) return false
  if (value.startsWith('/')) return !value.startsWith('//')
  if (!/^https:\/\/[^/]/i.test(value)) return false
  try {
    const url = new URL(value)
    return !!url.hostname && !url.username && !url.password
  } catch {
    return false
  }
}

export function settingsInput(saved: AdminSettings) {
  return z.object({
    siteName: z.string().trim().refine(name => !!name && [...name].length <= 48 && !/\p{Cc}/u.test(name), '请输入 1 至 48 字的站点名称'),
    logoUrl: z.string().trim().refine(validLogo, '请填写 HTTPS 地址、以 / 开头的站内路径，或留空'),
    registrationEnabled: z.boolean(),
    verifyRegistration: z.boolean(),
    passwordRecovery: z.boolean(),
    orderingPaused: z.boolean(),
    reason: reasonInput,
    smtp: z.object({
      enabled: z.boolean(),
      host: z.string().trim().max(253, '主机名过长').regex(/^[^\s\\/@?#[\]]*$/, '请填写主机名或 IP，不含协议和端口'),
      port: z.string().trim().refine(port => /^\d{1,5}$/.test(port) && Number(port) >= 1 && Number(port) <= 65535,
        '请输入 1 至 65535 的整数').transform(Number),
      tlsMode: z.enum(['starttls', 'tls']),
      username: z.string().trim().refine(s => [...s].length <= 254 && !/\p{Cc}/u.test(s), '请输入有效的用户名'),
      fromAddress: z.string().trim().refine(s => !s || (new TextEncoder().encode(s).length <= 254 && z.email().safeParse(s).success),
        '请输入有效的发件邮箱'),
      password: z.string().refine(s => [...s].length <= 1024 && !/\p{Cc}/u.test(s), '密码过长或包含控制字符'),
      clearPassword: z.boolean(),
    }).superRefine((smtp, ctx) => {
      const error = (field: keyof typeof smtp, message: string) =>
        ctx.addIssue({code: 'custom', path: [field], message})
      if ((smtp.enabled || smtp.password) && !smtp.host) error('host', '请输入 SMTP 主机')
      if (smtp.enabled && !smtp.fromAddress) error('fromAddress', '请输入发件邮箱')
      if (smtp.password && !smtp.username) error('username', '填写密码时需要用户名')
      if (smtp.clearPassword && smtp.password) error('password', '请先取消清除密码')
      const changed = (['host', 'port', 'tlsMode', 'username'] as const).some(k => smtp[k] !== saved.smtp[k])
      if (!smtp.password && saved.smtp.hasPassword && !smtp.clearPassword && changed) {
        error('password', '连接信息已更改，请重新填写密码或清除已存密码')
      } else if (smtp.enabled && smtp.username && !smtp.password && (!saved.smtp.hasPassword || smtp.clearPassword)) {
        if (smtp.clearPassword) error('username', '使用匿名连接时请一并清空用户名')
        else error('password', '请填写密码，或清空用户名以使用匿名连接')
      }
    }),
  }).superRefine(({smtp, verifyRegistration, passwordRecovery}, ctx) => {
    if (!smtp.enabled && (verifyRegistration || passwordRecovery)) {
      ctx.addIssue({code: 'custom', path: ['smtp', 'enabled'], message: '停用 SMTP 前，请先关闭注册验证码和密码找回。'})
    }
  }).transform(({smtp: {password, clearPassword, ...smtp}, ...values}): UpdateSettingsRequest => ({
    ...values,
    revision: saved.revision,
    smtp: {...smtp, ...(password && {password}), ...(clearPassword && {clearPassword})},
  }))
}

export type SettingsForm = z.input<ReturnType<typeof settingsInput>>

// Older servers omit the order switch from the settings response.
type SavedSettings = Omit<AdminSettings, 'orderingPaused'> & {orderingPaused?: boolean}

export function settingsDefaults({siteName, logoUrl, registrationEnabled, orderingPaused = false,
  verifyRegistration = false, passwordRecovery = false, smtp}: SavedSettings): SettingsForm {
  const {enabled, host, port, tlsMode, username, fromAddress} = smtp
  return {
    siteName, logoUrl, registrationEnabled, orderingPaused, verifyRegistration, passwordRecovery, reason: '',
    smtp: {enabled, host, port: String(port), tlsMode, username, fromAddress, password: '', clearPassword: false},
  }
}
