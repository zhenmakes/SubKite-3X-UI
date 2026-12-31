// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import type { Subscription, UsageCounter, UsageInput } from './api/client'
import { gib } from './domain'

export type UsageUnit = 'GiB' | '字节'
const maximum = (1n << 63n) - 1n

export function canReportUsage(sub: Subscription) {
  return !sub.xuiDelivery && (sub.status === 'active' || sub.status === 'exhausted') &&
    sub.lines.length > 0 && sub.lines.every(line => line.status === 'ready')
}

// 1 GiB = 2^30 bytes. Up to 30 decimal places preserve every byte exactly.
export function readingText(bytes: string, unit: UsageUnit) {
  if (unit === '字节') return bytes
  const n = BigInt(bytes)
  const fraction = String(n % gib * 5n ** 30n).padStart(30, '0').replace(/0+$/, '')
  return String(n / gib) + (fraction && '.' + fraction)
}

export function readingBytes(input: string, unit: UsageUnit) {
  const raw = input.trim()
  if (unit === '字节') {
    return /^(0|[1-9]\d{0,18})$/.test(raw) && BigInt(raw) <= maximum ? raw : undefined
  }
  if (!/^(0|[1-9]\d{0,9})(\.\d{1,30})?$/.test(raw)) return
  const [whole, fraction = ''] = raw.split('.')
  const scale = 10n ** BigInt(fraction.length)
  const scaled = BigInt(whole + fraction) * gib
  const bytes = (scaled + scale / 2n) / scale
  if ((scaled && !bytes) || scaled > maximum * scale) return
  return String(bytes)
}

export function trustedReadings(sub: Subscription) {
  if (!sub.usageAt) return sub.lines.map(() => '0')
  return sub.lines.map(line => {
    const counter = sub.usageCounters.find(c => c.code === line.code)
    return counter && readingBytes(counter.bytes, '字节')
  })
}

export function previewUsage(sub: Subscription, readings: (string | undefined)[]) {
  const prior = trustedReadings(sub)
  const counters: UsageCounter[] = []
  const regressions: string[] = []
  let total = 0n
  let trusted = 0n
  for (const [i, {code}] of sub.lines.entries()) {
    const bytes = readings[i]
    const old = prior[i]
    if (old === undefined) return {error: '可信读数不完整，请返回列表刷新后核对。'} as const
    if (bytes === undefined) return {error: '请检查各条线路的累计读数。'} as const
    counters.push({code, bytes})
    if (BigInt(bytes) < BigInt(old)) regressions.push(code)
    total += BigInt(bytes)
    trusted += BigInt(old)
  }
  const used = BigInt(sub.usedBytes)
  // Monthly plans retain the cumulative line counters across quota resets.
  if (!sub.monthlyQuotaBytes && trusted > used) return {error: '可信读数与累计用量不符，请返回列表刷新后核对。'} as const
  const delta = regressions.length ? 0n : total - trusted
  if (total > maximum || delta + used > maximum) return {error: '累计字节数超出允许范围，请核对读数。'} as const
  return {counters, regressions, delta: String(delta), projected: String(delta + used)} as const
}

export function usageAttempt(version: number, counters: UsageCounter[], reason: string, previous?: UsageInput): UsageInput {
  if (previous && previous.version === version && previous.reason === reason &&
      previous.counters.length === counters.length && previous.counters.every((c, i) =>
        c.code === counters[i].code && c.bytes === counters[i].bytes)) return previous
  return {version, counters, reason, requestId: crypto.randomUUID(), observedAt: new Date().toISOString()}
}
