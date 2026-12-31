// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { api, operations as shared, unwrap, type Model, type TicketInput } from './client'

export * from './client'

export const operations = {
  login: (body: Model['Credentials']) => shared.login(body),
  createTicket: (body: TicketInput) => unwrap(api.POST('/api/tickets', {body})),
  readNotification: (id: string) => unwrap(api.POST('/api/notifications/{id}/read', {params: {path: {id}}})),
  readAllNotifications: (throughId: string) => unwrap(api.POST('/api/notifications/read-all', {body: {throughId}})),
  register: (body: Model['Credentials']) => unwrap(api.POST('/api/auth/register', {body})),
  buy: (body: Model['Purchase']) => unwrap(api.POST('/api/orders', {body})),
  checkout: (id: string, method: Model['CheckoutMethod'], signal: AbortSignal, live: boolean) =>
    unwrap(api.POST('/api/orders/{id}/checkout', {params: {path: {id}, query: {method, live: live || undefined}}, signal})),
  checkPayment: (id: string, signal?: AbortSignal) =>
    unwrap(api.POST('/api/orders/{id}/check-payment', {params: {path: {id}}, signal})),
  cancel: (id: string) => unwrap(api.POST('/api/orders/{id}/cancel', { params: {path: {id}} })),
  link: (id: string, password: string, linkRevision: string) =>
    unwrap(api.POST('/api/subscriptions/{id}/link', {params: {path: {id}}, body: {password, linkRevision}})),
  revokeLink: (id: string, password: string, linkRevision: string) =>
    unwrap(api.POST('/api/subscriptions/{id}/link/revoke', {params: {path: {id}}, body: {password, linkRevision}})),
}
