// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { z } from 'zod'
import type { Model } from './api/client'
import { reasonInput } from './plan-input'

type Saved = Model['StripeSettings']

export function stripeAccount(saved: Saved, sandbox: boolean) {
  return sandbox === (saved.sandbox ?? true) ? saved : saved.alternate ?? {hasKey: false, hasWebhookSecret: false}
}

export function stripeInput(saved: Saved) {
  return z.object({
    enabled: z.boolean(),
    sandbox: z.boolean(),
    confirmLive: z.boolean(),
    apiKey: z.string(),
    webhookSecret: z.string(),
    removeWebhook: z.boolean(),
    reason: reasonInput,
  }).superRefine((values, ctx) => {
    const {enabled, sandbox, confirmLive, apiKey, webhookSecret, removeWebhook, reason} = values
    const account = stripeAccount(saved, sandbox)
    const error = (field: keyof typeof values, message: string) => ctx.addIssue({code: 'custom', path: [field], message})
    if (enabled && !sandbox && !confirmLive) error('confirmLive', '请确认启用真实收款')
    if (!account.hasKey && !apiKey && (enabled || webhookSecret)) {
      error('apiKey', sandbox ? '请填写 Stripe 测试 API 密钥' : '请填写 Stripe 生产 API 密钥')
    }
    const pattern = sandbox ? /^[rs]k_test_[A-Za-z0-9_-]{12,504}$/ : /^[rs]k_live_[A-Za-z0-9_-]{12,504}$/
    if (apiKey && !pattern.test(apiKey)) {
      error('apiKey', sandbox ? '请使用有效的 Stripe 沙箱密钥，不接受生产密钥或可发布密钥'
        : '请使用有效的 Stripe 生产密钥，不接受测试密钥或可发布密钥')
    }
    if (webhookSecret && !/^whsec_[A-Za-z0-9_-]{12,506}$/.test(webhookSecret)) {
      error('webhookSecret', '请填写有效的 Webhook 签名密钥')
    }
    if (!sandbox && enabled && (removeWebhook || (!webhookSecret && (!account.hasWebhookSecret || apiKey)))) {
      error('webhookSecret', '启用生产收款需填写对应的 Webhook 签名密钥')
    } else if (account.hasWebhookSecret && apiKey && !webhookSecret && !removeWebhook) {
      error('webhookSecret', '更换 API 密钥时，请重新填写签名密钥或确认移除原密钥')
    }
    if (removeWebhook && webhookSecret) error('webhookSecret', '移除原密钥时请留空')
    if (/[srp]k_(?:live|test)_|whsec_/i.test(reason) || [apiKey, webhookSecret].some(key => key && reason.includes(key))) {
      error('reason', '操作原因将记入审计日志，请勿填写密钥')
    }
  }).transform(({enabled, sandbox, confirmLive, apiKey, webhookSecret, removeWebhook, reason}): Model['UpdateStripeSettings'] => ({
    enabled, sandbox, ...(!sandbox && enabled && {confirmLive}), revision: saved.revision, reason,
    ...(apiKey && {apiKey}),
    ...(webhookSecret || (stripeAccount(saved, sandbox).hasWebhookSecret && removeWebhook) ? {webhookSecret} : {}),
  }))
}

export type StripeForm = z.input<ReturnType<typeof stripeInput>>

export function stripeDefaults(saved: Saved, sandbox = saved.sandbox ?? true): StripeForm {
  return {enabled: saved.enabled, sandbox, confirmLive: false, apiKey: '', webhookSecret: '', removeWebhook: false, reason: ''}
}
