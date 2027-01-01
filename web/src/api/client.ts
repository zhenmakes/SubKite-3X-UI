// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useInfiniteQuery, useQuery, QueryClient } from '@tanstack/react-query'
import createClient from 'openapi-fetch'
import type { paths, components } from './schema'
import { isDelivering, sessionRefreshDelay } from '../domain'
import { adminEntry } from '../entry'
import { blocksDelivery } from '../after-sales'

export type Model = components['schemas']
export type SetupStatus = Model['SetupStatus']
export type SiteSettings = Model['SiteSettings']
export type AdminSettings = Model['AdminSettings']
export type UpdateSettingsRequest = Model['UpdateSettingsRequest']
export type User = Model['User']
export type BrowserSession = Model['BrowserSession']
export type Notification = Model['Notification']
export type Ticket = Model['Ticket']
export type TicketDetail = Model['TicketDetail']
export type TicketInput = Model['TicketInput']
export type TicketReply = Model['TicketReply']
export type Order = Model['Order']
export type PaymentReview = Model['PaymentReview']
export type Subscription = Model['Subscription']
export type UsageInput = Model['UsageInput']
export type UsageCounter = Model['UsageCounter']
export type Plan = Model['Plan']
export type Line = Model['Line']
export type AdminUser = Model['AdminUser']
export type AdminPlan = Model['AdminPlan']
export type AdminLine = Model['AdminLine']
export type LineInput = Model['LineInput']
export type Panel = Model['Panel']
export type PanelInventory = Model['PanelInventory']
export type PanelInventorySummary = Model['PanelInventorySummary']
export type PanelNode = Model['PanelNode']
export type PanelInbound = Model['PanelInbound']
export type PanelInput = Model['PanelInput']
export type PanelSnapshot = Model['PanelSnapshot']
export type AuditEntry = Model['AuditEntry']
export type AuditSearchInput = Model['AuditSearchInput']

export const api = createClient<paths>({
  credentials: 'same-origin',
  headers: { 'X-Requested-With': 'XMLHttpRequest' },
  cache: 'no-store',
})
export const query = new QueryClient({
  defaultOptions: { queries: { retry: false, staleTime: 10_000 }, mutations: { retry: false, gcTime: 0 } },
})

type Result<T> = { data?: T; error?: unknown; response: Response }

export async function unwrap<T>(call: Promise<Result<T>>): Promise<NonNullable<T>> {
  const result = await call.catch(() => { throw new NoResponse('未收到服务器响应，请检查网络后刷新。') })
  const problem = result.error as Model['Error'] | undefined
  // Link confirmation can reject the password while the session remains valid.
  if (problem?.code === 'wrong_password') throw new WrongPassword(problem.message)
  if (result.response.status === 401 && !result.response.url.includes('/api/auth/') && !(adminEntry && result.response.url.endsWith('/api/setup'))) {
    void setSession(null)
  }
  if (result.data == null) {
    if (problem?.code === 'link_conflict') throw new LinkConflict(problem.message)
    if (result.response.status === 404 && result.response.url.includes('/api/me/sessions/') && result.response.url.endsWith('/revoke')) {
      throw new Error('此会话已过期或已退出，请查看最新的登录列表。')
    }
    if (problem?.code === 'settings_conflict') throw new SettingsConflict(problem.message)
    if (problem?.code === 'panel_conflict') throw new PanelConflict(problem.message)
    if (problem?.code === 'line_conflict') throw new LineConflict(problem.message)
    if (problem?.code === 'ticket_conflict') throw new TicketConflict(problem.message)
    if (problem?.code === 'support_conflict') throw new SupportConflict(problem.message)
    if (problem?.code === 'usage_conflict') throw new UsageConflict(problem.message)
    if (problem?.code === 'review_conflict') throw new ReviewConflict(problem.message)
    if (problem?.code === 'unconfirmed' || problem?.code === 'check_later') throw new PaymentCheckWait(problem.message)
    if ([403, 404].includes(result.response.status) && result.response.url.includes('/tickets/')) {
      if (result.response.url.endsWith('/context')) throw new Error('关联记录不存在或当前账户无权查看进度。')
      throw new TicketUnavailable('工单不存在或当前账户无权访问。')
    }
    if (problem && ['registration_closed', 'ordering_paused', 'email_disabled', 'invalid_code'].includes(problem.code)) {
      void query.invalidateQueries({queryKey: ['site']})
    }
    throw new Error(problem?.message || '操作未完成，请稍后重试。')
  }
  return result.data
}

export async function setSession(user: User | null) {
  await query.cancelQueries()
  query.removeQueries({ predicate: q => !['setup', 'me', 'plans', 'site'].includes(String(q.queryKey[0])) })
  query.setQueryData(['me'], user)
}

export async function refreshAfterPasswordChange(user: User) {
  if (query.getQueryData<User>(['me'])?.id !== user.id) return
  // The server reissued this browser's cookie. Drop stale private data and
  // refetch mounted views without replacing the signed-in account.
  await Promise.all([
    query.resetQueries({predicate: q => q.queryKey[1] === user.id}),
    query.invalidateQueries({queryKey: ['me']}),
  ])
}

export function useSite() {
  return useQuery({
    queryKey: ['site'],
    queryFn: ({signal}) => unwrap(api.GET('/api/site', {signal})),
    refetchInterval: 60_000,
  })
}

export function useSession() {
  return useQuery({
    queryKey: ['me'],
    queryFn: async ({signal}) => {
      const result = await api.GET('/api/me', {signal})
      if (result.response.status === 401) return null
      return unwrap(Promise.resolve(result))
    },
  })
}

export function usePlans() {
  return useQuery({
    queryKey: ['plans'],
    queryFn: ({signal}) => unwrap(api.GET('/api/plans', {signal})),
    staleTime: 0,
  })
}

export function useBrowserSessions(user: User) {
  return useQuery({
    queryKey: ['sessions', user.id],
    queryFn: ({signal}) => unwrap(api.GET('/api/me/sessions', {signal})),
    refetchInterval: q => sessionRefreshDelay(q.state.data ?? [], Date.now()),
    staleTime: 0,
    gcTime: 0,
  })
}

export function useUnreadCount(user: User) {
  return useQuery({
    queryKey: ['notifications', user.id, 'count'],
    queryFn: ({signal}) => unwrap(api.GET('/api/notifications/unread', {signal})),
    refetchInterval: 30_000,
    staleTime: 0,
    gcTime: 0,
  })
}

export function useNotifications(user: User, unread: boolean) {
  return useInfiniteQuery({
    queryKey: ['notifications', user.id, 'list', unread],
    initialPageParam: '',
    queryFn: ({pageParam, signal}) => unwrap(api.GET('/api/notifications', {
      params: {query: {before: pageParam || undefined, unread: unread || undefined}}, signal,
    })),
    getNextPageParam: page => page.nextBefore || undefined,
    staleTime: 0,
    gcTime: 0,
  })
}

export function useTickets(user: User, staff: boolean, status: string) {
  return useInfiniteQuery({
    queryKey: ['tickets', user.id, staff, status],
    initialPageParam: '',
    queryFn: ({pageParam, signal}) => {
      const params = {query: {before: pageParam || undefined, status: status || undefined}}
      return adminEntry ? unwrap(api.GET('/api/admin/tickets', {params, signal}))
        : unwrap(api.GET('/api/tickets', {params, signal}))
    },
    getNextPageParam: page => page.nextBefore || undefined,
    staleTime: 0,
    gcTime: 0,
  })
}

export function useTicket(user: User, staff: boolean, id: string) {
  return useQuery({
    queryKey: ['ticket', user.id, staff, id],
    queryFn: ({signal}) => {
      const params = {path: {id}}
      return adminEntry ? unwrap(api.GET('/api/admin/tickets/{id}', {params, signal}))
        : unwrap(api.GET('/api/tickets/{id}', {params, signal}))
    },
    // A reconnect must not silently change the revision of a pending retry.
    refetchOnReconnect: false,
    refetchOnWindowFocus: false,
    staleTime: 0,
    gcTime: 0,
  })
}

export function useTicketContext(user: User, id: string) {
  return useQuery({
    queryKey: ['ticket-context', user.id, id],
    queryFn: ({signal}) => unwrap(api.GET('/api/admin/tickets/{id}/context', {params: {path: {id}}, signal})),
    staleTime: 0,
    gcTime: 0,
  })
}

export function refreshTickets(user: User) {
  return Promise.all([
    query.invalidateQueries({queryKey: ['tickets', user.id]}),
    query.invalidateQueries({queryKey: ['notifications', user.id]}),
    query.invalidateQueries({queryKey: ['admin', user.id, 'audit']}),
  ])
}

export function useOrders(user: User) {
  return useQuery({
    queryKey: ['orders', user.id, adminEntry],
    queryFn: ({signal}) => adminEntry ? unwrap(api.GET('/api/admin/orders', {signal})) : unwrap(api.GET('/api/orders', {signal})),
    refetchInterval: q => {
      const rows = q.state.data
      if (rows?.some(o => isDelivering(o.status) && !blocksDelivery(o.refundState))) return 2500
      if (rows?.some(o => o.status === 'pending')) return 10_000
      if (rows?.some(o => blocksDelivery(o.refundState) && o.refundState !== 'refunded')) return 15_000
      // Keep the staff list current even when it opened before the first order.
      return adminEntry ? 30_000 : false
    },
  })
}

export function useOrderEvents(user: User, order: Order) {
  return useInfiniteQuery({
    // Reload the latest page when payment, delivery or review status changes.
    queryKey: ['order-events', user.id, adminEntry, order.id, order.status, order.alipayAttempt, order.stripeAttempt,
      order.epusdtAttempt, order.reviewPending, order.reviewReturned, order.refundState],
    enabled: !adminEntry || user.role === 'admin',
    initialPageParam: '',
    queryFn: ({pageParam, signal}) => {
      const params = {path: {id: order.id}, query: {before: pageParam || undefined}}
      return adminEntry ? unwrap(api.GET('/api/admin/orders/{id}/events', {params, signal}))
        : unwrap(api.GET('/api/orders/{id}/events', {params, signal}))
    },
    getNextPageParam: page => page.nextBefore || undefined,
    staleTime: 0,
    gcTime: 0,
  })
}

export function useOrder(user: User, id: string) {
  return useQuery({
    queryKey: ['order', user.id, id],
    queryFn: ({signal}) => unwrap(api.GET('/api/orders/{id}', {params: {path: {id}}, signal})),
    refetchInterval: q => {
      const order = q.state.data
      if (!order) return false
      if (order.status === 'pending') {
        const untilExpiry = Math.max(1000, Date.parse(order.payBefore) - Date.now() + 500)
        return Math.min(5000, untilExpiry)
      }
      if (blocksDelivery(order.refundState)) return order.refundState === 'refunded' ? false : 15_000
      return isDelivering(order.status) ? 2000 : false
    },
    staleTime: 0,
  })
}

export function useSubscriptions(user: User) {
  return useQuery({
    queryKey: ['subscriptions', user.id, adminEntry],
    queryFn: ({signal}) => adminEntry ? unwrap(api.GET('/api/admin/subscriptions', {signal})) : unwrap(api.GET('/api/subscriptions', {signal})),
    refetchInterval: q => {
      if (q.state.data?.some(s => isDelivering(s.status))) return 2500
      if (q.state.data?.some(s => s.xuiSyncPending)) return 5000
      return q.state.data?.some(s => s.xuiDelivery || s.nextResetAt) ? 60_000 : false
    },
    staleTime: 0,
  })
}

export function refresh() {
  return query.invalidateQueries({predicate: q =>
    ['orders', 'subscriptions', 'order', 'order-events', 'admin', 'plans', 'notifications', 'sessions', 'tickets', 'ticket', 'ticket-context']
      .includes(String(q.queryKey[0]))})
}

export class SettingsConflict extends Error {}
export class PanelConflict extends Error {}
export class LineConflict extends Error {}
export class WrongPassword extends Error {}
export class LinkConflict extends Error {}
export class TicketConflict extends Error {}
export class TicketUnavailable extends Error {}
export class SupportConflict extends Error {}
export class UsageConflict extends Error {}
export class ReviewConflict extends Error {}
export class PaymentCheckWait extends Error {}
export class NoResponse extends Error {}

export const operations = {
  replyTicket: (id: string, body: TicketReply) => adminEntry
    ? unwrap(api.POST('/api/admin/tickets/{id}/reply', {params: {path: {id}}, body}))
    : unwrap(api.POST('/api/tickets/{id}/reply', {params: {path: {id}}, body})),
  changePassword: (body: Model['ChangePasswordInput']) => unwrap(api.POST('/api/me/password', {body})),
  revokeSession: (id: string) => unwrap(api.POST('/api/me/sessions/{id}/revoke', {params: {path: {id}}})),
  revokeOtherSessions: () => unwrap(api.POST('/api/me/sessions/revoke-others')),
  login: (body: Model['Credentials']) => unwrap(api.POST('/api/auth/login', {body})),
  logout: () => unwrap(api.POST('/api/auth/logout')),
}
