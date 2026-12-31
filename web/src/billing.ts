// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import type { Model, Order, Plan } from './api/client'
import { formatGB, money } from './domain'

export type Months = Model['BillingMonths']
export const billingMonths = [1, 3, 6, 12] as const
export const periodName: Record<Months, string> = {1: '月付', 3: '季付', 6: '半年付', 12: '年付'}

export function planSummary(plan: Plan) {
  const period = plan.periods?.[0]
  const duration = period ? periodName[period.months] : plan.days + ' 天'
  return money(plan.priceMinor, plan.currency) + ' · ' + duration + ' · ' + formatGB(plan.quotaBytes) + (period ? '/月' : '')
}

export function orderTerms(order: Pick<Order, 'months' | 'monthlyQuotaBytes' | 'kind'>): [string, string][] {
  if (order.kind === 'topup') return [['加购有效期', '不延长订阅，按月重置的套餐仅当期有效']]
  if (!order.months) return []
  const rows: [string, string][] = [['计费周期', periodName[order.months] + ' · ' + order.months + ' 个月']]
  if (order.monthlyQuotaBytes) rows.push(['每月流量', formatGB(order.monthlyQuotaBytes)])
  return rows
}

export const resetRule = '每月按首次开通日的同一 UTC 时刻重置。遇短月取当月最后一天，剩余流量不结转。'
