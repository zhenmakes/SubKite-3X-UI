// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useInfiniteQuery, useQuery, QueryClient } from '@tanstack/react-query'
import createClient from 'openapi-fetch'
import type { paths, components } from './schema'
import { isDelivering, sessionRefreshDelay } from '../domain'

type Model = components['schemas']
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
export type PanelInput = Model['PanelInput']
export type PanelSnapshot = Model['PanelSnapshot']
export type AuditEntry = Model['AuditEntry']
export type AuditSearchInput = Model['AuditSearchInput']

const api = createClient<paths>({
  credentials: 'same-origin',
  headers: { 'X-Requested-With': 'XMLHttpRequest' },
  cache: 'no-store',
})
export const query = new QueryClient({
  defaultOptions: { queries: { retry: false, staleTime: 10_000 }, mutations: { retry: false, gcTime: 0 } },
})

type Result<T> = { data?: T; error?: unknown; response: Response }

async function unwrap<T>(call: Promise<Result<T>>): Promise<NonNullable<T>> {
  const result = await call.catch(() => { throw new NoResponse('未收到服务器响应，请检查网络后刷新。') })
  const problem = result.error as Model['Error'] | undefined
  // Link confirmation can reject the password while the session remains valid.
  if (problem?.code === 'wrong_password') throw new WrongPassword(problem.message)
  if (result.response.status === 401 && !result.response.url.includes('/api/auth/') && !result.response.url.endsWith('/api/setup')) {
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
    if ([403, 404].includes(result.response.status) && result.response.url.includes('/tickets/')) {
      if (result.response.url.endsWith('/context')) throw new Error('关联记录不存在或当前账户无权查看进度。')
      throw new TicketUnavailable('工单不存在或当前账户无权访问。')
    }
    if (problem?.code === 'registration_closed' || problem?.code === 'ordering_paused') void query.invalidateQueries({queryKey: ['site']})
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

export function useSetup() {
  return useQuery({
    queryKey: ['setup'],
    queryFn: ({signal}) => unwrap(api.GET('/api/setup', {signal})),
    staleTime: Infinity,
    networkMode: 'always',
  })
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
      return staff ? unwrap(api.GET('/api/admin/tickets', {params, signal}))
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
      return staff ? unwrap(api.GET('/api/admin/tickets/{id}', {params, signal}))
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

export function useReviews(user: User, state: string, orderId: string) {
  return useInfiniteQuery({
    queryKey: ['admin', user.id, 'payment-reviews', state, orderId],
    enabled: user.role === 'admin',
    initialPageParam: '',
    queryFn: ({pageParam, signal}) => unwrap(api.GET('/api/admin/payment-reviews', {
      params: {query: {state: state || undefined, before: pageParam || undefined, orderId: orderId || undefined}}, signal,
    })),
    getNextPageParam: page => page.nextBefore || undefined,
    staleTime: 0,
    gcTime: 0,
  })
}

export function useOrders(user: User, admin = false) {
  return useQuery({
    queryKey: ['orders', user.id, admin],
    queryFn: ({signal}) => admin ? unwrap(api.GET('/api/admin/orders', {signal})) : unwrap(api.GET('/api/orders', {signal})),
    refetchInterval: q => q.state.data?.some(o => isDelivering(o.status)) ? 2500 : false,
  })
}

export function useOrderEvents(user: User, order: Order, admin: boolean) {
  return useInfiniteQuery({
    // Reload the latest page when payment, delivery or review status changes.
    queryKey: ['order-events', user.id, admin, order.id, order.status, order.reviewPending, order.reviewReturned],
    enabled: !admin || user.role === 'admin',
    initialPageParam: '',
    queryFn: ({pageParam, signal}) => {
      const params = {path: {id: order.id}, query: {before: pageParam || undefined}}
      return admin ? unwrap(api.GET('/api/admin/orders/{id}/events', {params, signal}))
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
      if (order.status === 'pending') return Math.max(1000, Date.parse(order.payBefore) - Date.now() + 500)
      return isDelivering(order.status) ? 2000 : false
    },
    staleTime: 0,
  })
}

export function useSubscriptions(user: User, admin = false) {
  return useQuery({
    queryKey: ['subscriptions', user.id, admin],
    queryFn: ({signal}) => admin ? unwrap(api.GET('/api/admin/subscriptions', {signal})) : unwrap(api.GET('/api/subscriptions', {signal})),
    refetchInterval: q => q.state.data?.some(s => isDelivering(s.status)) ? 2500 : false,
    staleTime: 0,
  })
}

export function refresh() {
  return query.invalidateQueries({predicate: q =>
    ['orders', 'subscriptions', 'order', 'order-events', 'admin', 'plans', 'notifications', 'sessions', 'tickets', 'ticket', 'ticket-context']
      .includes(String(q.queryKey[0]))})
}

export function useOverview(user: User) {
  return useQuery({
    queryKey: ['admin', user.id, 'overview'],
    queryFn: ({signal}) => unwrap(api.GET('/api/admin/overview', {signal})),
    staleTime: 0,
  })
}

export function useAdminUsers(user: User) {
  return useQuery({
    queryKey: ['admin', user.id, 'users'],
    queryFn: ({signal}) => unwrap(api.GET('/api/admin/users', {signal})),
    staleTime: 0,
  })
}

export function useAdminPlans(user: User) {
  return useQuery({
    queryKey: ['admin', user.id, 'plans'],
    queryFn: ({signal}) => unwrap(api.GET('/api/admin/plans', {signal})),
    staleTime: 0,
  })
}

export function useAdminLines(user: User) {
  return useQuery({
    queryKey: ['admin', user.id, 'lines'],
    queryFn: ({signal}) => unwrap(api.GET('/api/admin/lines', {signal})),
    staleTime: 0,
    gcTime: 0,
  })
}

export function useAdminPanels(user: User, enabled = true) {
  return useQuery({
    enabled,
    queryKey: ['admin', user.id, 'panels'],
    queryFn: ({signal}) => unwrap(api.GET('/api/admin/panels', {signal})),
    staleTime: 0,
    gcTime: 0,
    refetchOnWindowFocus: false,
  })
}

export function useAdminSettings(user: User) {
  return useQuery({
    queryKey: ['admin', user.id, 'settings'],
    queryFn: ({signal}) => unwrap(api.GET('/api/admin/settings', {signal})),
    staleTime: 0,
    gcTime: 0,
    refetchOnWindowFocus: false,
  })
}

export function useAudit(user: User) {
  return useQuery({
    queryKey: ['admin', user.id, 'audit'],
    queryFn: ({signal}) => unwrap(api.GET('/api/admin/audit', {signal})),
    staleTime: 0,
  })
}

export function useAuditSearch(user: User, body?: AuditSearchInput) {
  return useQuery({
    queryKey: ['admin', user.id, 'audit', 'search', body],
    enabled: user.role === 'admin' && !!body,
    queryFn: ({signal}) => unwrap(api.POST('/api/admin/audit/search', {body: body!, signal})),
    staleTime: 0,
    gcTime: 0,
    refetchOnWindowFocus: false,
  })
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
export class NoResponse extends Error {}

export const operations = {
  reviewPayment: (id: string, body: Model['PaymentReviewInput']) =>
    unwrap(api.POST('/api/admin/payment-reviews/{id}', {params: {path: {id}}, body})),
  reportUsage: (id: string, body: UsageInput) =>
    unwrap(api.POST('/api/admin/subscriptions/{id}/usage', {params: {path: {id}}, body})),
  setSupport: (id: string, body: Model['SupportChange']) =>
    unwrap(api.POST('/api/admin/users/{id}/support', {params: {path: {id}}, body})),
  createTicket: (body: TicketInput) => unwrap(api.POST('/api/tickets', {body})),
  replyTicket: (id: string, body: TicketReply, staff: boolean) => staff
    ? unwrap(api.POST('/api/admin/tickets/{id}/reply', {params: {path: {id}}, body}))
    : unwrap(api.POST('/api/tickets/{id}/reply', {params: {path: {id}}, body})),
  changePassword: (body: Model['ChangePasswordInput']) => unwrap(api.POST('/api/me/password', {body})),
  revokeSession: (id: string) => unwrap(api.POST('/api/me/sessions/{id}/revoke', {params: {path: {id}}})),
  revokeOtherSessions: () => unwrap(api.POST('/api/me/sessions/revoke-others')),
  readNotification: (id: string) => unwrap(api.POST('/api/notifications/{id}/read', {params: {path: {id}}})),
  readAllNotifications: (throughId: string) => unwrap(api.POST('/api/notifications/read-all', {body: {throughId}})),
  createLine: (body: LineInput) => unwrap(api.POST('/api/admin/lines', {body})),
  updateLine: (code: string, body: LineInput) =>
    unwrap(api.POST('/api/admin/lines/{code}', {params: {path: {code}}, body})),
  removeLine: (code: string, revision: number, reason: string) =>
    unwrap(api.POST('/api/admin/lines/{code}/remove', {params: {path: {code}}, body: {revision, reason}})),
  createPanel: (body: PanelInput) => unwrap(api.POST('/api/admin/panels', {body})),
  updatePanel: (id: string, body: PanelInput) =>
    unwrap(api.POST('/api/admin/panels/{id}', {params: {path: {id}}, body})),
  checkPanel: (id: string, revision: number) =>
    unwrap(api.POST('/api/admin/panels/{id}/check', {params: {path: {id}}, body: {revision}})),
  removePanel: (id: string, revision: number, reason: string) =>
    unwrap(api.POST('/api/admin/panels/{id}/remove', {params: {path: {id}}, body: {revision, reason}})),
  updateSettings: (body: UpdateSettingsRequest) => unwrap(api.POST('/api/admin/settings', {body})),
  setup: (body: Model['SetupRequest']) => unwrap(api.POST('/api/setup', {body}).then(result => {
    // Another installation or a deployment change may have closed the wizard.
    if (result.error?.code === 'setup_complete' || result.error?.code === 'setup_forbidden') {
      void query.invalidateQueries({queryKey: ['setup']})
    }
    return result
  })),
  login: (body: Model['Credentials']) => unwrap(api.POST('/api/auth/login', {body})),
  register: (body: Model['Credentials']) => unwrap(api.POST('/api/auth/register', {body})),
  logout: () => unwrap(api.POST('/api/auth/logout')),
  buy: (body: Model['Purchase']) => unwrap(api.POST('/api/orders', {body})),
  pay: (id: string) => unwrap(api.POST('/api/orders/{id}/pay', { params: {path: {id}} })),
  cancel: (id: string) => unwrap(api.POST('/api/orders/{id}/cancel', { params: {path: {id}} })),
  link: (id: string, password: string, linkRevision: string) =>
    unwrap(api.POST('/api/subscriptions/{id}/link', {params: {path: {id}}, body: {password, linkRevision}})),
  revokeLink: (id: string, password: string, linkRevision: string) =>
    unwrap(api.POST('/api/subscriptions/{id}/link/revoke', {params: {path: {id}}, body: {password, linkRevision}})),
  retry: (id: string, reason: string) =>
    unwrap(api.POST('/api/admin/orders/{id}/retry', {params: {path: {id}}, body: {reason}})),
  pause: (id: string, reason: string) =>
    unwrap(api.POST('/api/admin/subscriptions/{id}/pause', {params: {path: {id}}, body: {reason}})),
  resume: (id: string, reason: string) =>
    unwrap(api.POST('/api/admin/subscriptions/{id}/resume', {params: {path: {id}}, body: {reason}})),
  enable: (id: string, reason: string) =>
    unwrap(api.POST('/api/admin/users/{id}/enable', {params: {path: {id}}, body: {reason}})),
  disable: (id: string, reason: string) =>
    unwrap(api.POST('/api/admin/users/{id}/disable', {params: {path: {id}}, body: {reason}})),
  createPlan: (body: Model['PlanInput']) => unwrap(api.POST('/api/admin/plans', {body})),
  updatePlan: (id: string, body: Model['PlanUpdate']) =>
    unwrap(api.POST('/api/admin/plans/{id}', {params: {path: {id}}, body})),
}
