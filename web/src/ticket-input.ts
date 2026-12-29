// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { z } from 'zod'
import type { TicketInput, TicketReply } from './api/client'

export const privacyHint = '请勿填写密码、密钥、令牌或完整订阅链接。'

// Catch common accidental pastes early. The server performs the full check.
const privateText = /\/(?:sub|mihomo)\/|\b(?:vless|vmess|trojan|ss|ssr|hysteria2?|hy2|tuic|wireguard):\/\/|\bBearer\s+\S|(?:password|passwd|pwd|passphrase|private[ _-]?key|api[ _-]?key|access[ _-]?token|token|密码|口令|私钥|密钥)["']?\s*[:=：＝]\s*\S/i

function safeText(value: string) {
  if (privateText.test(value)) return false
  try { return !privateText.test(decodeURIComponent(value)) }
  catch { return true }
}

function ticketText(limit: number, multiline: boolean) {
  return z.string().trim()
    .refine(value => {
      const size = [...value].length
      return size >= 2 && size <= limit
    }, '请输入 2 至 ' + limit + ' 个字')
    .refine(value => !/[^\p{L}\p{M}\p{N}\p{P}\p{S}\p{Zs}]/u.test(multiline ? value.replaceAll('\n', '') : value),
      '请移除不可见的特殊字符')
    .refine(safeText, privacyHint)
}

export const ticketSubject = ticketText(80, false)
export const ticketBody = ticketText(2000, true)

export function ticketLocation(hash: string) {
  if (hash === 'new') return {view: 'new', selection: ''} as const
  const match = /^(order|subscription|ticket)-([a-zA-Z0-9_-]{1,128})$/.exec(hash)
  if (!match) return {view: 'list'} as const
  if (match[1] === 'ticket') return {view: 'detail', id: match[2]} as const
  return {view: 'new', selection: hash} as const
}

// Kept only in the mounted editor, never in a query key or browser storage.
export type Attempt = {payload: string; requestId: string}

export function ticketAttempt(input: Omit<TicketReply, 'requestId'> | Omit<TicketInput, 'requestId'>, previous?: Attempt): Attempt {
  const payload = JSON.stringify(input)
  return previous?.payload === payload ? previous : {payload, requestId: crypto.randomUUID()}
}
