// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useQuery, QueryClient } from '@tanstack/react-query'
import createClient from 'openapi-fetch'
import type { paths, components } from './schema'
import { isDelivering } from '../domain'

type Model = components['schemas']
export type SetupStatus = Model['SetupStatus']
export type User = Model['User']
export type Order = Model['Order']
export type Subscription = Model['Subscription']
export type Plan = Model['Plan']
export type Line = Model['Line']
export type AdminUser = Model['AdminUser']
export type AdminPlan = Model['AdminPlan']
export type AuditEntry = Model['AuditEntry']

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
  const result = await call.catch(() => { throw new Error('未收到服务器响应，请检查网络后刷新。') })
  if (result.response.status === 401 && !result.response.url.includes('/api/auth/') && !result.response.url.endsWith('/api/setup')) {
    // Link rotation also returns 401 for a mistyped confirmation password.
    if (result.response.url.endsWith('/link')) void query.invalidateQueries({queryKey: ['me']})
    else void setSession(null)
  }
  if (result.data == null) {
    const message = (result.error as {message?: string} | undefined)?.message
    throw new Error(message || '操作未完成，请稍后重试。')
  }
  return result.data
}

export async function setSession(user: User | null) {
  await query.cancelQueries()
  query.removeQueries({ predicate: q => !['setup', 'me', 'plans'].includes(String(q.queryKey[0])) })
  query.setQueryData(['me'], user)
}

export function useSetup() {
  return useQuery({
    queryKey: ['setup'],
    queryFn: ({signal}) => unwrap(api.GET('/api/setup', {signal})),
    staleTime: Infinity,
    networkMode: 'always',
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

export function useOrders(user: User, admin = false) {
  return useQuery({
    queryKey: ['orders', user.id, admin],
    queryFn: ({signal}) => admin ? unwrap(api.GET('/api/admin/orders', {signal})) : unwrap(api.GET('/api/orders', {signal})),
    refetchInterval: q => q.state.data?.some(o => isDelivering(o.status)) ? 2500 : false,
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
  return query.invalidateQueries({predicate: q => ['orders', 'subscriptions', 'order', 'admin', 'plans'].includes(String(q.queryKey[0]))})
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

export function useAudit(user: User) {
  return useQuery({
    queryKey: ['admin', user.id, 'audit'],
    queryFn: ({signal}) => unwrap(api.GET('/api/admin/audit', {signal})),
    staleTime: 0,
  })
}

export const operations = {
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
  link: (id: string, password: string) =>
    unwrap(api.POST('/api/subscriptions/{id}/link', {params: {path: {id}}, body: {password}})),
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
