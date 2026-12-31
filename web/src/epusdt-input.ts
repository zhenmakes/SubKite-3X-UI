// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { z } from 'zod'
import type { Model } from './api/client'
import { reasonInput } from './plan-input'

type Saved = Model['EpusdtSettings']

function isGateway(value: string) {
  if (value.length > 1024 || !value.startsWith('https://') || !URL.canParse(value)) return false
  const url = new URL(value)
  const address = value.replace(/\/$/, '')
  return address === url.origin || (!url.port && address === url.origin + ':443')
}

export function epusdtInput(saved: Saved) {
  return z.object({
    enabled: z.boolean(),
    confirmLive: z.boolean(),
    gatewayUrl: z.string().trim().toLowerCase().refine(isGateway, '请填写 HTTPS 网关地址，不含路径、参数或凭据')
      .transform(value => new URL(value).origin),
    pid: z.string().trim().regex(/^[A-Za-z0-9_-]{1,128}$/, '请填写 1 至 128 位字母、数字、短横线或下划线组成的商户编号'),
    secretKey: z.string().refine(key => !key || (key !== 'epusdt_secret_key' && /^[!-~]{16,512}$/.test(key)),
      '请填写 16 至 512 位商户密钥，不可使用示例密钥或包含空格'),
    reason: reasonInput,
  }).superRefine(({enabled, confirmLive, gatewayUrl, pid, secretKey, reason}, ctx) => {
    if (enabled && !confirmLive) {
      ctx.addIssue({code: 'custom', path: ['confirmLive'], message: '请确认启用真实收款'})
    }
    if (!secretKey && (!saved.hasSecret || saved.gatewayUrl !== gatewayUrl || saved.pid !== pid)) {
      ctx.addIssue({code: 'custom', path: ['secretKey'],
        message: saved.hasSecret ? '更换网关或商户编号时，请重新填写商户密钥' : '请填写商户密钥'})
    }
    if (secretKey && reason.includes(secretKey)) {
      ctx.addIssue({code: 'custom', path: ['reason'], message: '操作原因将记入审计日志，请勿填写密钥'})
    }
    if (secretKey && pid.includes(secretKey)) {
      ctx.addIssue({code: 'custom', path: ['pid'], message: '商户编号中请勿填写密钥'})
    }
    if (secretKey && gatewayUrl.includes(secretKey.toLowerCase())) {
      ctx.addIssue({code: 'custom', path: ['gatewayUrl'], message: '网关地址中请勿填写密钥'})
    }
  }).transform(({secretKey, confirmLive, ...values}): Model['UpdateEpusdtSettings'] => ({
    ...values, revision: saved.revision, ...(values.enabled && {confirmLive}), ...(secretKey && {secretKey}),
  }))
}

export type EpusdtForm = z.input<ReturnType<typeof epusdtInput>>

export function epusdtDefaults({enabled, gatewayUrl, pid}: Saved): EpusdtForm {
  return {enabled, gatewayUrl, pid, secretKey: '', confirmLive: false, reason: ''}
}
