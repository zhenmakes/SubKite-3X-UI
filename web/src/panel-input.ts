// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { z } from 'zod'
import type { PanelInput } from './api/client'
import { reasonInput } from './plan-input'

// Basic entry checks only. The server checks the destination again at dial time.
function validBase(value: string) {
  if (!/^https:\/\/[\w.:[\]-]+(?:\/[a-z\d._~-]+)*\/?$/i.test(value)) return false
  if (/\/\.{1,2}(?:\/|$)/.test(value) || /\/panel\/api(?:\/|$)/i.test(value)) return false
  try {
    const url = new URL(value)
    return (url.hostname.includes('.') || url.hostname.startsWith('[')) && url.port !== '0'
  } catch {
    return false
  }
}

export function panelInput(revision: number) {
  return z.object({
    name: z.string().trim().refine(name => !!name && [...name].length <= 48 && !/\p{Cc}/u.test(name),
      '请输入 1 至 48 字的面板名称'),
    baseUrl: z.string().trim().max(1024, '地址过长').refine(value => !value || validBase(value),
      '请填写公网 HTTPS 地址，可带管理路径，请勿包含账号、查询参数或 /panel/api'),
    token: z.string().refine(value => !value || /^[!-~]{16,512}$/.test(value), '令牌应为 16 至 512 位可见 ASCII 字符，不含空格'),
    enabled: z.boolean(),
    reason: reasonInput,
  }).superRefine(({name, baseUrl, token, reason}, ctx) => {
    if (!revision && !baseUrl) ctx.addIssue({code: 'custom', path: ['baseUrl'], message: '请填写面板地址'})
    if ((!revision || baseUrl) && !token) ctx.addIssue({code: 'custom', path: ['token'],
      message: revision ? '修改地址需重新填写 API 令牌' : '请填写 API 令牌'})
    if (token && (name.includes(token) || reason.includes(token))) {
      ctx.addIssue({code: 'custom', path: ['token'], message: '请勿将令牌填入名称或操作原因'})
    }
  }).transform(({baseUrl, token, ...rest}): PanelInput => ({
    ...rest, revision, ...(baseUrl && {baseUrl}), ...(token && {token}),
  }))
}
