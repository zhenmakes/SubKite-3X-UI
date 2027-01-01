// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useMutation, useQuery } from '@tanstack/react-query'
import { afterSalesUpdating } from '../after-sales'
import { adminEntry } from '../entry'
import { api, query, refresh, unwrap, type Model, type User } from './client'

type Input = Model['RefundInput'] | Model['CompensationInput']

export function useAfterSales(user: User, id: string) {
  const params = {path: {id}}
  const queryKey = ['after-sales', user.id, adminEntry, id]
  const sales = useQuery({
    queryKey,
    queryFn: ({signal}) => adminEntry
      ? unwrap(api.GET('/api/admin/orders/{id}/after-sales', {params, signal}))
      : unwrap(api.GET('/api/orders/{id}/after-sales', {params, signal})),
    staleTime: 0,
    gcTime: 0,
    refetchInterval: q => {
      if (q.state.error) return false
      if (afterSalesUpdating(q.state.data)) return 5000
      return q.state.data?.refund?.state === 'requested' ? 15_000 : false
    },
  })
  const update = useMutation({
    networkMode: 'always',
    async mutationFn(body: Input) {
      if (query.getQueryData<User>(['me'])?.id !== user.id) throw new Error('当前账号已变更，请刷新页面。')
      if ('requestId' in body) {
        if (!adminEntry) throw new Error('仅管理员可发放补偿。')
        return unwrap(api.POST('/api/admin/orders/{id}/compensate', {params, body}))
      }
      return adminEntry ? unwrap(api.POST('/api/admin/orders/{id}/refund', {params, body}))
        : unwrap(api.POST('/api/orders/{id}/refund', {params, body}))
    },
    async onSuccess(data) {
      await query.cancelQueries({queryKey})
      if (query.getQueryData<User>(['me'])?.id !== user.id) return
      query.setQueryData(queryKey, data)
      void refresh()
    },
    onError: () => { void query.invalidateQueries({queryKey}) },
  })
  return {sales, update}
}
