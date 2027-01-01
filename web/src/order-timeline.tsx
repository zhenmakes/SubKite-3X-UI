// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useRef, useState } from 'react'
import { History, RefreshCw } from 'lucide-react'
import { refresh, useOrderEvents, type Order, type User } from './api/client'
import { dateTime, deliveryName, money, orderSource, paymentCheckText } from './domain'
import { orderTerms } from './billing'
import { OrderService, ServiceLink } from './order-service'
import { Button, Details, Failure, Modal, Notice, Status } from './ui'
import './order-timeline.css'

const labels: Record<string, string> = {
  'order.created': '订单已创建',
  'order.cancelled': '订单已取消',
  'order.xui_approved': '管理员已批准测试交付',
  'order.xui_auto': '已绑定 3X-UI 自动交付',
  'order.granted': '管理员已赠送权益',
  'refund.requested': '已提交退款申请',
  'refund.approved': '退款申请已批准',
  'refund.rejected': '退款申请已驳回',
  'refund.refunded': '已全额退款',
  'refund.failed': '退款失败',
  'refund.check': '重新查询退款结果',
  'refund.attention': '退款待人工核实',
  'order.compensated': '已安排订单补偿',
  'order.compensation_applied': '订单补偿已生效',
  'payment.alipay_checkout': '已发起支付宝沙箱支付',
  'payment.stripe_checkout': '已发起 Stripe 测试支付',
  'payment.epusdt_checkout': '已发起 EPUSDT 正式支付',
  'payment.applied': '付款已入账',
  'payment.review': '异常款项待核对',
  'payment.checking': '已开始核对异常款项',
  'payment.returned': '异常款项已登记退回',
  'delivery.partial': '订单交付待重试',
  'delivery.failed': '订单交付失败',
  'delivery.retry': '已安排重新交付',
  'delivery.delivered': '模拟交付已完成',
}

function eventTone(kind: string) {
  if (['order.granted', 'delivery.delivered', 'payment.applied', 'refund.refunded', 'order.compensation_applied'].includes(kind)) return 'success'
  if (['delivery.failed', 'delivery.partial', 'payment.review', 'refund.failed', 'refund.attention'].includes(kind)) return 'attention'
  return 'normal'
}

export function OrderTimeline({user, order}: {user: User; order: Order}) {
  const events = useOrderEvents(user, order)
  const items = events.data?.pages.flatMap(page => page.items) ?? []
  const rows = useRef<HTMLOListElement>(null)
  const loadEarlier = async () => {
    const page = await events.fetchNextPage()
    if (page.isSuccess) requestAnimationFrame(() => {
      const first = rows.current?.children.item(items.length)
      if (first instanceof HTMLElement) first.focus()
    })
  }
  return <section className="order-timeline" aria-label="订单进度">
    <header>
      <h3><History size={16} aria-hidden/>订单进度
        {items.length > 5 && <small className="dimmed font-normal">已加载 {items.length} 条</small>}
      </h3>
      <button type="button" className="help-link" aria-label="刷新订单进度" onClick={() => refresh()} disabled={events.isFetching}>
        <RefreshCw size={14} className={events.isFetching ? 'animate-spin' : ''} aria-hidden/>刷新
      </button>
    </header>
    {events.isPending ? <p role="status">正在加载订单进度…</p>
      : events.error && !events.isFetchNextPageError ? <Failure error={events.error} retry={events.refetch}/>
      : !items.length ? <p role="status">暂无进度记录</p> : <>
        <ol ref={rows} tabIndex={items.length > 5 ? 0 : undefined} aria-label="按时间倒序排列的进度记录">
          {items.map(({kind, createdAt}, index) => <li data-tone={eventTone(kind)} key={index} tabIndex={-1}>
            <span>{order.legacyPayment && kind === 'payment.applied' ? '历史模拟入账'
              : order.legacyPayment && kind === 'payment.returned' ? '历史模拟退回'
              : order.paymentLive && kind === 'payment.alipay_checkout' ? '已发起支付宝正式支付'
              : order.paymentLive && kind === 'payment.stripe_checkout' ? '已发起 Stripe 正式支付'
              : order.paymentLive && kind === 'payment.returned' ? '已登记退回，请核对原支付账户'
              : (order.alipayAttempt || order.stripeAttempt || order.epusdtAttempt) && kind === 'payment.applied' ? orderSource(order) + '付款已入账'
              : (order.alipayAttempt || order.stripeAttempt) && kind === 'payment.returned' ? '沙箱款项已登记退回'
              : order.autoDelivery && kind === 'delivery.delivered' ? '3X-UI 自动交付已完成'
              : order.xuiDelivery && kind === 'delivery.delivered' ? '测试交付已完成'
              : Object.hasOwn(labels, kind) ? labels[kind] : '订单状态已更新'}</span>
            <time dateTime={createdAt}>{dateTime(createdAt, true)}</time>
          </li>)}
        </ol>
        {events.isFetchNextPageError && <Failure error={events.error} retry={loadEarlier}/>}
        {events.hasNextPage && !events.isFetchNextPageError && <Button variant="plain" size="sm" className="w-full"
          disabled={events.isFetching} loading={events.isFetchingNextPage}
          onClick={loadEarlier}>加载更早记录</Button>}
      </>}
  </section>
}

export function AdminProgress({user, order, close}: {user: User; order: Order; close: () => void}) {
  const [service, setService] = useState(false)
  if (service) return <OrderService user={user} order={order} close={() => setService(false)}/>
  const check = order.paymentCheck
  return <Modal title="订单详情" description={order.planName + ' · ' + order.id} close={close}>
    <Details rows={[
      ['订单状态', <Status value={order.status}/>],
      ...(order.ownerId ? [['用户编号', order.ownerId] as [string, string]] : []),
      ['交付方式', deliveryName(order)],
      ...orderTerms(order),
      ...(orderSource(order) ? [['订单类型', orderSource(order)] as [string, string]] : []),
      ['订单原价', money(order.amountMinor, order.currency)],
      ...(check ? [['自动查单', paymentCheckText(check) + ' · ' + check.attempts + ' 次'] as [string, string]] : []),
      ...(check?.lastAt ? [['最近查单', dateTime(check.lastAt, true)] as [string, string]] : []),
      ...(check?.nextAt ? [['预计下次查单', dateTime(check.nextAt, true)] as [string, string]] : []),
    ]}/>
    {check?.state === 'attention' && <div className="mb-4">
      <Notice warn>自动查单已结束，仍无法确认是否付款。请在支付渠道核实交易结果，核实前请勿要求用户再次付款。</Notice>
    </div>}
    {user.role === 'admin' && <ServiceLink order={order} open={() => setService(true)}/>}
    <OrderTimeline user={user} order={order}/>
  </Modal>
}
