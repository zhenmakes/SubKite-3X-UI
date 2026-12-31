// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { z } from 'zod'
import type { AdminLine, AdminPlan, Model } from './api/client'
import { billingMonths } from './billing'
import { gib, money } from './domain'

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

const fixedPrice = z.object({
  days: z.string().trim().refine(value => /^[1-9]\d{0,3}$/.test(value) && Number(value) <= 3660,
    '请输入 1 至 3660 的整数').transform(Number),
  priceMinor: amount,
})

export const planInput = z.object({
  name: z.string().trim().refine(name => !!name && Array.from(name).length <= 48, '请输入 1 至 48 字的套餐名称'),
  mode: z.enum(['fixed', 'monthly']),
  days: z.string(),
  priceMinor: z.string(),
  prices: z.array(z.object({enabled: z.boolean(), value: z.string()})).length(billingMonths.length),
  quotaBytes: quota,
  topupMinor: amount,
  topupBytes: quota,
  active: z.boolean(),
  autoDelivery: z.boolean(),
  lineCodes: z.array(z.string().min(1)).min(1, '请至少选择一条线路').max(maxPlanLines, '最多可选 16 条线路')
    .refine(codes => new Set(codes).size === codes.length, '不能重复选择线路'),
  reason: reasonInput,
}).transform(({mode, days, priceMinor, prices, ...common}, ctx) => {
  if (mode === 'fixed') {
    const fixed = fixedPrice.safeParse({days, priceMinor})
    if (fixed.success) return {...common, ...fixed.data}
    for (const {path, message} of fixed.error.issues) ctx.addIssue({code: 'custom', path, message})
    return z.NEVER
  }
  const periods: Model['BillingPeriods'] = []
  for (const [index, months] of billingMonths.entries()) {
    if (!prices[index].enabled) continue
    const price = amount.safeParse(prices[index].value)
    if (price.success) periods.push({months, priceMinor: price.data})
    else ctx.addIssue({code: 'custom', path: ['prices', index, 'value'], message: price.error.issues[0].message})
  }
  if (!prices.some(price => price.enabled)) {
    ctx.addIssue({code: 'custom', path: ['mode'], message: '请至少选择一个计费周期'})
  }
  if (!periods.length) return z.NEVER
  return {...common, periods, days: 0, priceMinor: periods[0].priceMinor}
})

export function planDefaults(plan?: AdminPlan, lines: AdminLine[] = []): z.input<typeof planInput> {
  const enabled = lines.filter(line => line.enabled).map(line => line.code)
  const defaults = ['JP', 'US'].filter(code => enabled.includes(code))
  return {
    name: plan?.name ?? '',
    mode: plan?.periods?.length ? 'monthly' : 'fixed',
    prices: billingMonths.map(months => {
      const period = plan?.periods?.find(p => p.months === months)
      return {enabled: !!period, value: period ? money(period.priceMinor, 'CNY').slice(1) : ''}
    }),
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
