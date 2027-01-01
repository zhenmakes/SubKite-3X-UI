// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { z } from 'zod'
import type { Model } from './api/client'
import { reasonInput } from './plan-input'

export const mailKinds = {
  register: '注册验证码', reset: '密码找回', verify: '邮箱验证', test: '测试邮件',
  expiry: '订阅到期', usage: '流量提醒', ticket: '工单动态', payment: '付款成功', delivery: '交付完成',
} satisfies Record<Model['MailKind'], string>

export function mailPlaceholder(kind: Model['MailKind']) {
  switch (kind) {
    case 'test': return ''
    case 'register':
    case 'reset':
    case 'verify': return '{{code}}'
    default: return '{{detail}}'
  }
}
const errors: Record<string, string> = {
  smtp_config: '请检查 SMTP 配置',
  smtp_tls: '加密连接失败，请检查证书与加密方式',
  smtp_auth: '请核对 SMTP 用户名与密码',
  smtp_rejected: '邮件服务器拒绝接收',
  smtp_temporary: '邮件服务暂不可用',
  smtp_network: '连接邮件服务器失败',
  smtp_timeout: '邮件服务响应超时',
  smtp_unknown: '发送结果未知',
  expired: '已过有效期',
  settings_changed: '邮件设置已变更',
  superseded: '已失效或不再符合发送条件',
}
const status = {pending: '待发送', sending: '发送中', sent: '已发送', failed: '失败', cancelled: '已取消'}

export function mailResult(delivery: Model['MailDelivery']) {
  const {status: state, attempts, errorCode} = delivery
  const tone = state === 'sent' ? 'ok' : state === 'failed' ? 'attention' : state === 'cancelled' ? 'off' : 'working'
  const label = state === 'pending' && attempts > 0 ? '等待重试' : status[state]
  const detail = errorCode && state !== 'sent'
    ? Object.hasOwn(errors, errorCode) ? errors[errorCode] : '发送状态异常'
    : ''
  return {label, tone, detail}
}

export function mailInput(kind: Model['MailKind']) {
  const placeholder = mailPlaceholder(kind)
  const valid = (text: string) => !/[{}]/.test(text.replaceAll('{{site}}', ''))
  return z.object({
    subject: z.string().trim().refine(text => !!text && [...text].length <= 120 && !/\p{Cc}/u.test(text),
      '请输入 1 至 120 字的单行主题')
      .refine(valid, '主题仅支持 {{site}}'),
    body: z.string().refine(text => !!text.trim() && [...text].length <= 2000 && !/\p{Cc}/u.test(text.replace(/[\n\t]/g, '')),
      '请输入 1 至 2000 字的邮件正文')
      .refine(text => valid(placeholder ? text.replaceAll(placeholder, '') : text), '请检查占位符')
      .refine(text => !placeholder || text.includes(placeholder), '请在正文中保留 ' + placeholder),
    reason: reasonInput,
  })
}
