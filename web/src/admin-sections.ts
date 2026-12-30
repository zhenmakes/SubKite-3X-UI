// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useRouterState } from '@tanstack/react-router'
import {
  Activity, Boxes, ChartPie, CreditCard, Layers3, MessagesSquare, ReceiptText, Route, ScanSearch, Server, Settings2, Users,
} from 'lucide-react'

export const sections = [
  {label: '', items: [
    {id: 'overview', name: '运营总览', icon: ChartPie},
  ]},
  {label: '业务管理', items: [
    {id: 'users', name: '用户管理', icon: Users},
    {id: 'plans', name: '套餐管理', icon: Boxes},
    {id: 'orders', name: '订单管理', icon: ReceiptText},
    {id: 'reviews', name: '付款核对', icon: ScanSearch},
    {id: 'subscriptions', name: '订阅管理', icon: Layers3},
    {id: 'tickets', name: '工单管理', icon: MessagesSquare},
  ]},
  {label: '资源管理', items: [
    {id: 'lines', name: '线路管理', icon: Route},
    {id: 'panels', name: '面板管理', icon: Server},
  ]},
  {label: '系统管理', items: [
    {id: 'payments', name: '支付渠道', icon: CreditCard},
    {id: 'audit', name: '审计日志', icon: Activity},
    {id: 'settings', name: '系统设置', icon: Settings2},
  ]},
] as const

type Item = typeof sections[number]['items'][number]
export type AdminView = Item['id']

export function adminLocation(view: AdminView) {
  return {to: '/admin', search: view === 'overview' ? {} : {view}}
}

const items = sections.flatMap<Item>(section => section.items)

export function useAdminSection() {
  return useRouterState({select: ({location}) =>
    items.find(item => item.id === location.search.view) ?? items[0],
  })
}
