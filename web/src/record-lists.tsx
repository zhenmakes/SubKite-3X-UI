// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import type { ColumnDef } from '@tanstack/react-table'
import { ArrowRight, Layers3, ReceiptText, type LucideIcon } from 'lucide-react'
import { useOrders, type Order, type User } from './api/client'
import { adminEntry } from './entry'
import { dateTime, deliveryName, kindText, money, orderSource } from './domain'
import { periodName } from './billing'
import { reviewSummary } from './review-text'
import { Records, RecordItem } from './records'
import { Button, Failure, LineStatus, Loader, Status } from './ui'

export function Empty({ icon: Icon, title, description, children }: {
  icon: LucideIcon; title: string; description: string; children?: ReactNode
}) {
  return <section className="surface empty account-empty">
    <div className="empty-icon"><Icon size={21} aria-hidden/></div>
    <div>
      <h2>{title}</h2>
      <p className="subtext">{description}</p>
    </div>
    {children}
  </section>
}

export function NoRecord({name}: {name: '订阅' | '订单'}) {
  const subscription = name === '订阅'
  const description = subscription ? '套餐开通后，可在这里查看剩余流量、获取订阅链接。' : '下单后，可在这里查看订单状态和交付进度。'
  return <Empty icon={subscription ? Layers3 : ReceiptText} title={`暂无${name}`}
    description={adminEntry ? `用户的${name}记录会显示在这里。` : description}>
    {!adminEntry && <Button asChild><Link to="/">选购套餐 <ArrowRight size={15}/></Link></Button>}
  </Empty>
}

export function Orders({user, actions, detail}: {
  user: User; actions: (order: Order) => ReactNode; detail?: (orders: Order[]) => ReactNode
}) {
  const orders = useOrders(user)
  if (orders.error) return <Failure error={orders.error} retry={orders.refetch}/>
  if (orders.isPending) return <Loader/>
  if (!orders.data.length) return <NoRecord name="订单"/>
  const columns: ColumnDef<Order>[] = [
    {header: '购买项目 / 订单号', id: 'item', accessorFn: o => [o.planName, kindText[o.kind], o.id, o.ownerId, orderSource(o), deliveryName(o)].join(' '),
      cell: ({row: {original: o}}) => <>
        <RecordItem name={o.planName} kind={kindText[o.kind] + (o.months ? ' · ' + periodName[o.months] : '')} id={o.id}/>
        {o.xuiDelivery && <small className="usage-sampled">{deliveryName(o)}</small>}
        {reviewSummary(o) && <small className="order-exceptions" data-pending={o.reviewPending > 0}>
          异常款项 {reviewSummary(o)}
        </small>}
      </>},
    {header: '订单原价', accessorFn: o => money(o.amountMinor, o.currency),
      cell: ({row: {original: o}, getValue}) => <>
        {String(getValue())}
        {orderSource(o) && <small className="usage-sampled">{orderSource(o)}</small>}
      </>},
    adminEntry ? {header: '线路', id: 'lines', cell: ({row}) => row.original.lines?.length ? <LineStatus lines={row.original.lines}/> : '—'}
      : {header: '下单时间', accessorFn: o => dateTime(o.createdAt)},
    {header: '状态', accessorKey: 'status', cell: ({row: {original: o}}) => <Status value={o.status}/>},
    {header: '操作', id: 'actions', cell: ({row}) => actions(row.original)},
  ]
  return <>
    <Records rows={orders.data} columns={columns} placeholder={adminEntry ? '搜索订单号、用户编号或购买项目' : '搜索订单号或购买项目'}
      label={adminEntry ? '全部订单' : '订单记录'}/>
    {detail?.(orders.data)}
  </>
}
