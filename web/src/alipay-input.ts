// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { z } from 'zod'
import type { Model } from './api/client'
import { reasonInput } from './plan-input'

type Saved = Model['AlipaySettings']

// Password inputs strip pasted line breaks. Normalize a full PEM block to
// the same Base64 format accepted by the server for single-line keys.
const key = z.string().trim().transform(value =>
  value.replace(/^-----BEGIN ((?:RSA )?(?:PRIVATE|PUBLIC) KEY)-----([\s\S]+)-----END \1-----$/, '$2').trim())

export function alipayInput(saved: Saved) {
  return z.object({
    enabled: z.boolean(),
    appId: z.string().trim(),
    sellerId: z.string().trim(),
    privateKey: key,
    alipayPublicKey: key,
    reason: reasonInput,
  }).superRefine((values, ctx) => {
    const {enabled, appId, sellerId, privateKey, alipayPublicKey} = values
    const error = (field: keyof typeof values, message: string) => ctx.addIssue({code: 'custom', path: [field], message})
    if (!enabled && !saved.hasKeys && !appId && !sellerId && !privateKey && !alipayPublicKey) return
    if (!/^\d{1,32}$/.test(appId)) error('appId', '请输入 1 至 32 位数字的 APP ID')
    if (!/^\d{1,32}$/.test(sellerId)) error('sellerId', '请输入 1 至 32 位数字的卖家 UID')
    const changed = appId !== saved.appId || sellerId !== saved.sellerId
    if (!saved.hasKeys || changed || privateKey || alipayPublicKey) {
      const hint = saved.hasKeys && changed ? '应用或卖家已改变，请重新填写' : '请填写'
      if (!privateKey) error('privateKey', hint + '应用私钥')
      if (!alipayPublicKey) error('alipayPublicKey', hint + '支付宝公钥')
    }
  }).transform(({privateKey, alipayPublicKey, ...values}): Model['UpdateAlipaySettings'] => ({
    ...values, revision: saved.revision, ...(privateKey && {privateKey, alipayPublicKey}),
  }))
}

export type AlipayForm = z.input<ReturnType<typeof alipayInput>>

export function alipayDefaults({enabled, appId, sellerId}: Saved): AlipayForm {
  return {enabled, appId, sellerId, privateKey: '', alipayPublicKey: '', reason: ''}
}
