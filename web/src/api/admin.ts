// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { api, PanelConflict, query, unwrap, type AuditSearchInput, type LineInput, type Model, type Panel, type PanelInput,
  type UpdateSettingsRequest, type UsageInput, type User } from './client'

export * from './client'

export function useSetup() {
  return useQuery({
    queryKey: ['setup'],
    queryFn: ({signal}) => unwrap(api.GET('/api/setup', {signal})),
    staleTime: Infinity,
    networkMode: 'always',
  })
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

export function usePanelInventory(user: User, panel?: Panel) {
  return useQuery({
    enabled: user.role === 'admin' && !!panel?.inventory?.syncedAt,
    queryKey: ['admin', user.id, 'inventory', panel?.id, panel?.revision],
    queryFn: async ({signal}) => {
      if (!panel) throw new Error('请选择主控。')
      const result = await unwrap(api.GET('/api/admin/panels/{id}/inventory', {params: {path: {id: panel.id}}, signal}))
      if (result.panelId !== panel.id || result.revision !== panel.revision) {
        throw new PanelConflict('主控信息已变化，请重新载入后核对。')
      }
      return result
    },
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

export function useAdminMail(user: User) {
  return useQuery({
    queryKey: ['admin', user.id, 'mail'],
    enabled: user.role === 'admin',
    queryFn: ({signal}) => unwrap(api.GET('/api/admin/mail', {signal})),
    refetchInterval: q => q.state.data?.deliveries?.some(item =>
      item.status === 'pending' || item.status === 'sending') ? 3000 : false,
    staleTime: 0,
    gcTime: 0,
  })
}

export function useAlipaySettings(user: User) {
  return useQuery({
    queryKey: ['admin', user.id, 'alipay'],
    enabled: user.role === 'admin',
    queryFn: ({signal}) => unwrap(api.GET('/api/admin/payments/alipay', {signal})),
    staleTime: 0,
    gcTime: 0,
    refetchOnWindowFocus: false,
  })
}

export function useStripeSettings(user: User) {
  return useQuery({
    queryKey: ['admin', user.id, 'stripe'],
    enabled: user.role === 'admin',
    queryFn: ({signal}) => unwrap(api.GET('/api/admin/payments/stripe', {signal})),
    staleTime: 0,
    gcTime: 0,
    refetchOnWindowFocus: false,
  })
}

export function useEpusdtSettings(user: User) {
  return useQuery({
    queryKey: ['admin', user.id, 'epusdt'],
    enabled: user.role === 'admin',
    queryFn: ({signal}) => unwrap(api.GET('/api/admin/payments/epusdt', {signal})),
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

export const operations = {
  updateEpusdt: (body: Model['UpdateEpusdtSettings']) => unwrap(api.POST('/api/admin/payments/epusdt', {body})),
  updateStripe: (body: Model['UpdateStripeSettings']) => unwrap(api.POST('/api/admin/payments/stripe', {body})),
  updateAlipay: (body: Model['UpdateAlipaySettings']) => unwrap(api.POST('/api/admin/payments/alipay', {body})),
  reviewPayment: (id: string, body: Model['PaymentReviewInput']) =>
    unwrap(api.POST('/api/admin/payment-reviews/{id}', {params: {path: {id}}, body})),
  reportUsage: (id: string, body: UsageInput) =>
    unwrap(api.POST('/api/admin/subscriptions/{id}/usage', {params: {path: {id}}, body})),
  setSupport: (id: string, body: Model['SupportChange']) =>
    unwrap(api.POST('/api/admin/users/{id}/support', {params: {path: {id}}, body})),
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
  syncPanel: (id: string, revision: number) =>
    unwrap(api.POST('/api/admin/panels/{id}/sync', {params: {path: {id}}, body: {revision}})),
  removePanel: (id: string, revision: number, reason: string) =>
    unwrap(api.POST('/api/admin/panels/{id}/remove', {params: {path: {id}}, body: {revision, reason}})),
  updateSettings: (body: UpdateSettingsRequest) => unwrap(api.POST('/api/admin/settings', {body})),
  testMail: (revision: number) => unwrap(api.POST('/api/admin/mail/test', {body: {revision}})),
  updateMailTemplate: (body: Model['MailTemplateInput']) => unwrap(api.POST('/api/admin/mail/template', {body})),
  setup: (body: Model['SetupRequest']) => unwrap(api.POST('/api/setup', {body}).then(result => {
    // Another installation or a deployment change may have closed the wizard.
    if (result.error?.code === 'setup_complete' || result.error?.code === 'setup_forbidden') {
      void query.invalidateQueries({queryKey: ['setup']})
    }
    return result
  })),
  grant: (id: string, reason: string, xuiDelivery: boolean) =>
    unwrap(api.POST('/api/admin/orders/{id}/grant', {params: {path: {id}}, body: {reason, xuiDelivery}})),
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
