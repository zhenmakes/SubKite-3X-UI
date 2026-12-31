// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { z } from 'zod'
import type { Model } from './api/client'
import { reasonInput } from './plan-input'

type Saved = Model['StripeSettings']

export function stripeInput(saved: Saved) {
  return z.object({
    enabled: z.boolean(),
    apiKey: z.string(),
    webhookSecret: z.string(),
    removeWebhook: z.boolean(),
    reason: reasonInput,
  }).superRefine((values, ctx) => {
    const {enabled, apiKey, webhookSecret, removeWebhook, reason} = values
    const error = (field: keyof typeof values, message: string) => ctx.addIssue({code: 'custom', path: [field], message})
    if (!saved.hasKey && !apiKey && (enabled || webhookSecret)) error('apiKey', '请填写 Stripe 测试 API 密钥')
    if (apiKey && !/^[rs]k_test_[A-Za-z0-9_-]{12,504}$/.test(apiKey)) {
      error('apiKey', '请使用有效的 Stripe 沙箱密钥，不接受生产密钥或可发布密钥')
    }
    if (webhookSecret && !/^whsec_[A-Za-z0-9_-]{12,506}$/.test(webhookSecret)) {
      error('webhookSecret', '请填写有效的 Webhook 签名密钥')
    }
    if (saved.hasWebhookSecret && apiKey && !webhookSecret && !removeWebhook) {
      error('webhookSecret', '更换 API 密钥时，请重新填写签名密钥或确认移除原密钥')
    }
    if (removeWebhook && webhookSecret) error('webhookSecret', '移除原密钥时请留空')
    if (/[srp]k_(?:live|test)_|whsec_/i.test(reason) || [apiKey, webhookSecret].some(key => key && reason.includes(key))) {
      error('reason', '操作原因将记入审计日志，请勿填写密钥')
    }
  }).transform(({enabled, apiKey, webhookSecret, removeWebhook, reason}): Model['UpdateStripeSettings'] => ({
    enabled, revision: saved.revision, reason,
    ...(apiKey && {apiKey}),
    ...(webhookSecret || (saved.hasWebhookSecret && removeWebhook) ? {webhookSecret} : {}),
  }))
}

export type StripeForm = z.input<ReturnType<typeof stripeInput>>

export function stripeDefaults({enabled}: Saved): StripeForm {
  return {enabled, apiKey: '', webhookSecret: '', removeWebhook: false, reason: ''}
}
