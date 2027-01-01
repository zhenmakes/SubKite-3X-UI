// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useEffect, useState } from 'react'
import { useRouter } from '@tanstack/react-router'
import { ArrowUpRight, Database, Layers3, ListChecks, Users, Wallet } from 'lucide-react'
import { adminLocation, useAdminSection, type AdminView } from './admin-sections'
import {
  useAudit, useOrders, useOverview, type Order, type User,
} from './api/admin'
import { dateTime, money } from './domain'
import { blocksDelivery, needsReview } from './after-sales'
import { auditAction } from './audit-input'
import { AuditLog } from './audit'
import { AdminOrders, AdminSubscriptions } from './admin-records'
import { Failure, Loader, Notice } from './ui'
import { ManagePlans, ManageUsers } from './management'
import { ManageLines } from './lines'
import { ManagePanels } from './panels'
import { Settings } from './settings'
import { Payments } from './payments'
import { Tickets } from './tickets'
import { PaymentReviews } from './reviews'
import './admin.css'

export function Admin({user}: {user: User}) {
  const {id: tab} = useAdminSection()
  const router = useRouter()
  const open = (view: AdminView) => void router.navigate(adminLocation(view))
  // An order opened from the table is a one-time filter. Keep it out of
  // URLs, history state and subsequent visits to the reviews page.
  const [reviewOrder, setReviewOrder] = useState('')
  useEffect(() => router.subscribe('onBeforeNavigate', ({toLocation}) => {
    if (!('view' in toLocation.search) || toLocation.search.view !== 'reviews') setReviewOrder('')
  }), [router])
  if (user.role !== 'admin') return <Notice warn>此页面仅限管理员使用。</Notice>
  return <>
    {tab === 'overview' && <Overview user={user} open={open}/>}
    {tab === 'users' && <ManageUsers user={user}/>}
    {tab === 'plans' && <ManagePlans user={user}/>}
    {tab === 'orders' && <AdminOrders user={user} reviews={id => { setReviewOrder(id); open('reviews') }}/>}
    {tab === 'reviews' && <PaymentReviews user={user} initialOrderId={reviewOrder}/>}
    {tab === 'subscriptions' && <AdminSubscriptions user={user}/>}
    {tab === 'tickets' && <Tickets user={user} staff/>}
    {tab === 'lines' && <ManageLines user={user}/>}
    {tab === 'panels' && <ManagePanels key={user.id} user={user}/>}
    {tab === 'payments' && <Payments user={user}/>}
    {tab === 'audit' && <AuditLog user={user}/>}
    {tab === 'settings' && <Settings user={user}/>}
  </>
}

function Overview({user, open}: {user: User; open: (tab: AdminView) => void}) {
  const {data, error, refetch} = useOverview(user)
  if (error) return <Failure error={error} retry={refetch}/>
  if (!data) return <Loader/>

  const metrics = [
    {label: '累计实收（退款前）', value: money(data.revenueMinor, 'CNY'), detail: <>
      {data.paidOrders} 笔已付款 · 不含沙箱
      {data.refundedMinor !== undefined && data.refundCount !== undefined &&
        <><br/>累计退款 {money(data.refundedMinor, 'CNY')} · {data.refundCount} 笔</>}
    </>, icon: Wallet, tab: 'orders'},
    {label: '普通用户', value: data.users, detail: `${data.disabledUsers} 个已禁用`, icon: Users, tab: 'users'},
    {label: '有效订阅', value: data.activeSubscriptions, detail: `${data.activePlans} 个在售套餐`, icon: Layers3, tab: 'subscriptions'},
    {label: '待跟进订单', value: data.attentionOrders, detail: `共 ${data.orders} 笔订单`, icon: ListChecks, tab: 'orders'},
  ] as const
  return <div className="overview">
    <div className="surface metrics">
      {metrics.map(({label, value, detail, icon: Icon, tab}) => <button key={label} onClick={() => open(tab)}>
        <span><Icon size={16} aria-hidden/>{label}</span>
        <strong>{value}</strong>
        <small>{detail}</small>
      </button>)}
    </div>
    <div className="overview-grid">
      <section className="surface">
        <header><h2>订单分布</h2>
          <button className="help-link" onClick={() => open('orders')}>查看订单 <ArrowUpRight size={14}/></button>
        </header>
        <OrderBreakdown user={user}/>
      </section>
      <section className="surface">
        <header><h2>最近活动</h2>
          <button className="help-link" onClick={() => open('audit')}>查看日志 <ArrowUpRight size={14}/></button>
        </header>
        <RecentEvents user={user}/>
      </section>
    </div>
    <div className="db-indicator"><Database size={14} aria-hidden/>
      数据库 · {data.database === 'sqlite' ? 'SQLite' : 'PostgreSQL'}
    </div>
  </div>
}

const buckets = [
  ['已交付', 'var(--ok)'], ['交付中', 'var(--accent)'], ['待跟进', 'var(--warn)'],
  ['待处理', 'var(--muted)'], ['已关闭', 'var(--outline)'],
] as const
function bucket(order: Order) {
  if (order.reviewPending > 0 || order.paymentCheck?.state === 'attention' || needsReview(order.refundState)) return 2
  if (order.refundState === 'refunded') return 4
  if (blocksDelivery(order.refundState)) return 3
  switch (order.status) {
    case 'delivered': return 0
    case 'processing': case 'paid': return 1
    case 'partial': case 'failed': case 'review': return 2
    case 'pending': return 3
    default: return 4
  }
}

function OrderBreakdown({user}: {user: User}) {
  const {data, error, refetch} = useOrders(user)
  if (error) return <Failure error={error} retry={refetch}/>
  if (!data) return <Loader/>
  const counts = buckets.map(() => 0)
  for (const order of data) counts[bucket(order)]++
  const total = data.length
  let offset = 0
  const segments = buckets.map(([, color], index) => {
    const start = offset
    offset += counts[index] * 100 / (total || 1)
    return `${color} ${start}% ${offset}%`
  })
  return <div className="order-distribution">
    <div className="order-ring" aria-hidden style={{background: total ? `conic-gradient(${segments.join(', ')})` : 'var(--border)'}}>
      <div><strong>{total}</strong>总订单</div>
    </div>
    <dl>{buckets.map(([label, color], index) => <div key={label}>
      <dt><i style={{background: color}}/>{label}</dt><dd>{counts[index]}</dd>
    </div>)}</dl>
  </div>
}

function RecentEvents({user}: {user: User}) {
  const {data, error, refetch} = useAudit(user)
  if (error) return <Failure error={error} retry={refetch}/>
  if (!data) return <Loader/>
  if (!data.length) return <p className="subtext my-auto py-12 text-center">暂无操作记录</p>
  return <ol className="recent-events">{data.slice(0, 5).map(event => <li key={event.id}>
    <span>{auditAction(event)}</span>
    <span title={event.actor}>{event.actor || '系统'}</span>
    <time dateTime={event.createdAt}>{dateTime(event.createdAt)}</time>
  </li>)}</ol>
}
