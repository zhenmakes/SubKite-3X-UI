// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useState, type ReactNode } from 'react'
import type { ColumnDef } from '@tanstack/react-table'
import {
  Activity, ArrowUpRight, Boxes, ChartPie, Database, Layers3, ListChecks, MessagesSquare, ReceiptText, Route,
  ScanSearch, Server, Settings2, Users, Wallet,
} from 'lucide-react'
import {
  useAudit, useOrders, useOverview, type AuditEntry, type Order, type User,
} from './api/client'
import { dateTime, money, statusText } from './domain'
import { Records, RecordItem } from './records'
import { Failure, Loader, Notice } from './ui'
import { ManagePlans, ManageUsers } from './management'
import { ManageLines } from './lines'
import { ManagePanels } from './panels'
import { Settings } from './settings'
import { Tickets } from './tickets'
import { PaymentReviews } from './reviews'
import './admin.css'

const tabs = [
  ['overview', '运营总览', ChartPie],
  ['users', '用户管理', Users],
  ['plans', '套餐管理', Boxes],
  ['orders', '全部订单', ReceiptText],
  ['reviews', '付款核对', ScanSearch],
  ['subscriptions', '订阅管理', Layers3],
  ['tickets', '工单管理', MessagesSquare],
  ['lines', '线路管理', Route],
  ['panels', '面板管理', Server],
  ['audit', '审计日志', Activity],
  ['settings', '系统设置', Settings2],
] as const

type Tab = (typeof tabs)[number][0]

export function Admin({user, orders, subscriptions}: {
  user: User; orders: (reviews: (id: string) => void) => ReactNode; subscriptions: ReactNode
}) {
  const [tab, setTab] = useState<Tab>('overview')
  const [reviewOrder, setReviewOrder] = useState('')
  if (user.role !== 'admin') return <Notice warn>此页面仅限管理员使用。</Notice>
  return <>
    <div className="admin-tabs" role="group" aria-label="管理视图">
      {tabs.map(([id, name, Icon]) =>
        <button key={id} aria-pressed={tab === id} onClick={() => { setReviewOrder(''); setTab(id) }}>
          <Icon size={15} aria-hidden/>{name}
        </button>)}
    </div>
    {tab === 'overview' && <Overview user={user} open={setTab}/>}
    {tab === 'users' && <ManageUsers user={user}/>}
    {tab === 'plans' && <ManagePlans user={user}/>}
    {tab === 'orders' && orders(id => { setReviewOrder(id); setTab('reviews') })}
    {tab === 'reviews' && <PaymentReviews user={user} initialOrderId={reviewOrder}/>}
    {tab === 'subscriptions' && subscriptions}
    {tab === 'tickets' && <Tickets user={user} staff/>}
    {tab === 'lines' && <ManageLines user={user}/>}
    {tab === 'panels' && <ManagePanels key={user.id} user={user}/>}
    {tab === 'audit' && <AuditLog user={user}/>}
    {tab === 'settings' && <Settings user={user}/>}
  </>
}

function Overview({user, open}: {user: User; open: (tab: Tab) => void}) {
  const {data, error, refetch} = useOverview(user)
  if (error) return <Failure error={error} retry={refetch}/>
  if (!data) return <Loader/>

  const metrics = [
    {label: '累计模拟入账', value: money(data.revenueMinor, 'CNY'), detail: `${data.paidOrders} 笔已付款`, icon: Wallet, tab: 'orders'},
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
  ['待付款', 'var(--muted)'], ['已关闭', 'var(--outline)'],
] as const
function bucket(order: Order) {
  if (order.reviewPending > 0) return 2
  switch (order.status) {
    case 'delivered': return 0
    case 'processing': case 'paid': return 1
    case 'partial': case 'failed': case 'review': return 2
    case 'pending': return 3
    default: return 4
  }
}

function OrderBreakdown({user}: {user: User}) {
  const {data, error, refetch} = useOrders(user, true)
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

const actionNames: Record<string, string> = {
  'payment.checking': '开始付款核对', 'payment.returned': '模拟退回异常款项',
  'usage.accepted': '计入模拟用量', 'usage.regression': '模拟计数回退',
  'ticket.created': '新建工单', 'ticket.replied': '回复工单', 'ticket.closed': '关闭工单',
  'account.password': '修改登录密码', 'session.revoke': '退出指定会话', 'session.revoke_others': '退出其他会话',
  'line.created': '新建线路', 'line.updated': '修改线路', 'line.removed': '移除线路',
  'panel.created': '添加面板', 'panel.updated': '修改面板', 'panel.removed': '移除面板', 'panel.checked': '测试面板连接',
  'settings.updated': '修改系统设置',
  'admin.created': '创建管理员',
  'user.disabled': '禁用用户', 'user.enabled': '启用用户',
  'user.support_granted': '授予客服权限', 'user.support_revoked': '撤销客服权限',
  'plan.created': '新建套餐', 'plan.updated': '修改套餐', 'plan.published': '上架套餐', 'plan.unpublished': '下架套餐',
  'subscription.pause': '暂停订阅', 'subscription.resume': '恢复订阅', 'subscription.link_issued': '签发订阅链接',
  'subscription.link_revoked': '撤销订阅链接',
  'delivery.partial': statusText.partial, 'delivery.failed': '交付失败', 'delivery.delivered': '完成交付', 'delivery.retry': '重新交付',
  'order.created': '创建订单', 'order.cancelled': '取消订单', 'payment.review': '收款待核对', 'payment.applied': '模拟付款入账',
}

function RecentEvents({user}: {user: User}) {
  const {data, error, refetch} = useAudit(user)
  if (error) return <Failure error={error} retry={refetch}/>
  if (!data) return <Loader/>
  if (!data.length) return <p className="subtext my-auto py-12 text-center">暂无操作记录</p>
  return <ol className="recent-events">{data.slice(0, 5).map(event => <li key={event.id}>
    <span>{actionNames[event.action] ?? event.action}</span>
    <span title={event.actor}>{event.actor || '系统'}</span>
    <time dateTime={event.createdAt}>{dateTime(event.createdAt)}</time>
  </li>)}</ol>
}

function AuditLog({user}: {user: User}) {
  const {data, error, refetch} = useAudit(user)
  if (error) return <Failure error={error} retry={refetch}/>
  if (!data) return <Loader/>
  const columns: ColumnDef<AuditEntry>[] = [
    {header: '操作 / 对象编号', id: 'item',
      accessorFn: e => [e.action, actionNames[e.action], e.subject].join(' '),
      cell: ({row: {original: e}}) => <RecordItem name={actionNames[e.action] ?? e.action} id={e.subject}/>},
    {header: '操作人', accessorFn: e => e.actor || '系统'},
    {header: '时间', accessorFn: e => dateTime(e.createdAt)},
    {header: '操作原因或详情', accessorFn: e => {
      if (e.action === 'admin.created' && e.detail === 'web') return '网页安装向导'
      if (e.action === 'admin.created' && e.detail === 'cli') return '命令行'
      if (e.action.startsWith('ticket.')) return e.detail === 'staff' ? '客服操作' : '用户操作'
      return e.detail || '—'
    }},
  ]
  return <div className="audit-log">
    <Records rows={data} columns={columns} placeholder="搜索最近 100 条操作记录" label="审计日志"/>
  </div>
}
