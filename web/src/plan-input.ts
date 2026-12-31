// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { z } from 'zod'
import type { AdminLine, AdminPlan } from './api/client'
import { money } from './domain'

const gib = 1073741824n
const amount = z.string().trim()
  .regex(/^\d{1,6}(?:\.\d{1,2})?$/, '请输入 0.01 至 999999.99 元，最多两位小数')
  .transform(value => {
    const [whole, fraction = ''] = value.split('.')
    return (BigInt(whole) * 100n + BigInt(fraction.padEnd(2, '0'))).toString()
  })
  .refine(value => value !== '0', '金额必须大于 0')
const quota = z.string().trim()
  .refine(value => /^[1-9]\d{0,6}$/.test(value) && Number(value) <= 1048576, '请输入 1 至 1048576 的整数')
  .transform(value => (BigInt(value) * gib).toString())

export const reasonInput = z.string().trim().refine(value => {
  const length = Array.from(value).length
  return length >= 2 && length <= 300
}, '请填写 2 至 300 字的操作原因')

export const maxPlanLines = 16

export const planInput = z.object({
  name: z.string().trim().refine(name => !!name && Array.from(name).length <= 48, '请输入 1 至 48 字的套餐名称'),
  days: z.string().trim().refine(value => /^[1-9]\d{0,3}$/.test(value) && Number(value) <= 3660,
    '请输入 1 至 3660 的整数').transform(Number),
  priceMinor: amount,
  quotaBytes: quota,
  topupMinor: amount,
  topupBytes: quota,
  active: z.boolean(),
  autoDelivery: z.boolean(),
  lineCodes: z.array(z.string().min(1)).min(1, '请至少选择一条线路').max(maxPlanLines, '最多可选 16 条线路')
    .refine(codes => new Set(codes).size === codes.length, '不能重复选择线路'),
  reason: reasonInput,
})

export function planDefaults(plan?: AdminPlan, lines: AdminLine[] = []): z.input<typeof planInput> {
  const enabled = lines.filter(line => line.enabled).map(line => line.code)
  const defaults = ['JP', 'US'].filter(code => enabled.includes(code))
  return {
    name: plan?.name ?? '',
    days: String(plan?.days ?? 30),
    priceMinor: plan ? money(plan.priceMinor, 'CNY').slice(1) : '',
    quotaBytes: plan ? String(BigInt(plan.quotaBytes) / gib) : '',
    topupMinor: plan ? money(plan.topupMinor, 'CNY').slice(1) : '',
    topupBytes: plan ? String(BigInt(plan.topupBytes) / gib) : '',
    active: plan?.active ?? false,
    autoDelivery: plan?.autoDelivery ?? false,
    lineCodes: plan ? plan.lineCodes : defaults.length ? defaults : enabled.slice(0, 1),
    reason: '',
  }
}

export function canPublish(codes: string[], lines: AdminLine[], autoDelivery = false) {
  return codes.length > 0 && codes.every(code => lines.some(line =>
    line.code === code && line.enabled && (!autoDelivery || line.autoDelivery)))
}
