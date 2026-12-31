// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import type { APIResponse } from '@playwright/test'

export type SessionCheck = '首次查询会话' | '改密失败后查询会话' | '改密成功后查询会话'
type Operation = SessionCheck | '注册用户' | '登录管理员' | '注册客服' | '登录客服' | '登录其他设备'
  | '检查登录状态' | '检查管理权限' | '创建订单' | '赠送权益' | '查询订阅' | '创建工单' | '创建周期套餐' | '下架周期套餐'

const codes = new Set([
  'invalid', 'unauthorized', 'forbidden', 'rate_limit', 'account_exists', 'registration_closed',
  'setup_required', 'not_found', 'ordering_paused', 'plan_changed', 'conflict', 'restricted',
  'unavailable', 'internal', 'invalid_ticket', 'sensitive_ticket', 'ticket_conflict',
])

// Never include the request, response or parser exception in a failure.
export async function expectApi<T = unknown>(operation: Operation, pending: Promise<APIResponse>, expected?: 401 | 403): Promise<T> {
  const response = await pending.catch(() => null)
  if (!response) throw new Error(`${operation} HTTP=none type=transport code=unknown`)
  const mime = response.headers()['content-type']?.split(';')[0].trim().toLowerCase()
  const type = mime === 'application/json' ? 'json' : mime === 'text/plain' ? 'text' : mime === 'text/html' ? 'html' : 'other'
  const body: unknown = type === 'json' ? await response.json().catch(() => undefined) : undefined
  if (body !== undefined && (expected ? response.status() === expected : response.ok())) return body as T

  const code = body && typeof body === 'object' && 'code' in body && typeof body.code === 'string' && codes.has(body.code)
    ? body.code : 'unknown'
  throw new Error(`${operation} HTTP=${response.status()} type=${type} code=${code}`)
}
