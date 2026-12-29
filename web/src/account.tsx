// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useEffect, useState, type ReactNode } from 'react'
import { Link, useRouterState } from '@tanstack/react-router'
import {
  ArrowRight, CalendarDays, KeyRound, Layers3, LockKeyhole,
  Plus, ReceiptText, RefreshCw, type LucideIcon,
} from 'lucide-react'
import type { ColumnDef } from '@tanstack/react-table'
import { Admin } from './admin'
import { Notifications } from './notifications'
import { Security } from './security'
import { Tickets } from './tickets'
import { AdminProgress } from './order-timeline'
import { canReportUsage } from './usage-input'
import { UsageReport } from './usage-report'
import { reviewSummary } from './review-text'
import { Records, RecordItem } from './records'
import { refresh, useOrders, usePlans, useSession, useSite, useSubscriptions, type User, type Order, type Subscription, type Plan } from './api/client'
import { accessAllowed, canExtend, dateTime, formatGB, isRetryable, kindText, money, usage } from './domain'
import { show } from './overlay'
import { Button, Failure, LineStatus, Loader, Notice, Status, ViewAction } from './ui'
import './account.css'

type AccountPage = 'orders' | 'subscriptions' | 'admin' | 'notifications' | 'security' | 'tickets'

function Empty({ icon: Icon, title, description, children }: {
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

function AccountWall() {
  const {data: site} = useSite()
  return <Empty icon={LockKeyhole} title="登录后查看账户信息" description="使用邮箱登录，即可管理订阅并查看订单记录。">
    <div className="actions">
      <Button onClick={() => show({view: 'auth', mode: 'login'})}>登录</Button>
      {site?.registrationEnabled && <Button variant="outline" onClick={() => show({view: 'auth', mode: 'register'})}>注册</Button>}
    </div>
  </Empty>
}

function NoRecord({name, admin = false}: {name: '订阅' | '订单'; admin?: boolean}) {
  const subscription = name === '订阅'
  const description = subscription ? '套餐开通后，可在这里查看剩余流量、获取订阅链接。' : '下单后，可在这里查看付款状态和交付进度。'
  return <Empty icon={subscription ? Layers3 : ReceiptText} title={`暂无${name}`}
    description={admin ? `用户的${name}记录会显示在这里。` : description}>
    {!admin && <Button asChild><Link to="/">选购套餐 <ArrowRight size={15}/></Link></Button>}
  </Empty>
}

function UsageCard({sub, plan, unavailable, paused}: {sub: Subscription; paused: boolean; plan?: Plan; unavailable: boolean}) {
  const {remaining, percent} = usage(sub.usedBytes, sub.totalBytes)
  return <article className="surface subscription" id={'subscription-' + sub.id} tabIndex={-1}>
    <header>
      <div className="flex flex-wrap items-center gap-3"><h2>{sub.planName}</h2><Status value={sub.status}/></div>
      <span className="subscription-id">订阅号 <span className="mono">{sub.id}</span></span>
    </header>
    <div className="subscription-grid">
      <section aria-label="流量和有效期">
        <dl className="quota">
          <div>
            <dt>剩余流量</dt>
            <dd className="number">{remaining}</dd>
          </div>
          <div className="expiry">
            <dt><CalendarDays size={14} aria-hidden/>到期时间</dt>
            <dd>{dateTime(sub.expiresAt)}</dd>
          </div>
        </dl>
        <div className="meter" role="meter" aria-valuenow={percent} aria-label="已用流量百分比" aria-valuemin={0} aria-valuemax={100}>
          <div style={{width: `${percent}%`}}/>
        </div>
        <div className="meter-labels"><span>已用 {formatGB(sub.usedBytes)} · {percent}%</span><span>共 {formatGB(sub.totalBytes)}</span></div>
        <p className="usage-sampled">{sub.usageAt ? <>可信采集时间 <time dateTime={sub.usageAt}>{dateTime(sub.usageAt)}</time></>
          : '模拟用量尚未采集'}</p>
      </section>
      <section className="routes">
        <div className="flex items-center justify-between gap-2"><h3>已关联线路</h3><small className="subtext">手动选线 · 累计模拟用量</small></div>
        {sub.lines?.length ? <LineStatus lines={sub.lines} counters={sub.usageCounters}/> : <p className="subtext mt-4">等待线路就绪</p>}
      </section>
    </div>
    {sub.usageReview && <Notice warn>最近一次核对{sub.usageCheckedAt && '（' + dateTime(sub.usageCheckedAt) + '）'}
      发现线路计数回退。整批读数未计入用量，当前仍显示最后可信读数。</Notice>}
    {sub.usageStale && <Notice warn>可信用量已超过 24 小时未更新，请留意后续采集结果。</Notice>}
    {sub.status === 'paused' && <Notice warn>订阅已暂停，暂停期间有效期继续计算。请联系管理员确认状态。</Notice>}
    {unavailable && canExtend(sub.status) && <Notice>该套餐已下架，暂时无法续费或加购流量。</Notice>}
    {sub.status === 'exhausted' && !paused && plan && <Notice warn>流量已用尽。有效期内可加购流量或续费。</Notice>}
    <footer>
      <div className="actions">
        <small className="subtext">更新于 {dateTime(sub.updatedAt)}</small>
        <Link to="/tickets" hash={'subscription-' + sub.id} className="text-link">新建工单</Link>
      </div>
      <div className="actions">
        {!paused && sub.status === 'expired' && <Button asChild><Link to="/">重新选购</Link></Button>}
        {!paused && canExtend(sub.status) && plan && <>
          <Button variant="outline" onClick={() => show({view: 'confirm', intent: {kind: 'topup', subscription: sub, plan}})}><Plus size={15}/>加购流量</Button>
          <Button variant="outline" onClick={() => show({view: 'confirm', intent: {kind: 'renew', subscription: sub, plan}})}>续费</Button>
        </>}
        {accessAllowed(sub.status) && <Button onClick={() => show({view: 'download', subscription: sub})}>
          <KeyRound size={15}/>{sub.hasLink ? '重置订阅链接' : '获取订阅链接'}
        </Button>}
      </div>
    </footer>
  </article>
}

function Subscriptions({user}: {user: User}) {
  const subs = useSubscriptions(user)
  const {data: site} = useSite()
  const plans = usePlans()
  const hash = useRouterState({select: state => state.location.hash})
  const target = subs.data?.some(sub => 'subscription-' + sub.id === hash) ? hash : undefined
  useEffect(() => {
    if (target) document.getElementById(target)?.focus()
  }, [target])
  if (subs.error) return <Failure error={subs.error} retry={subs.refetch}/>
  if (subs.isPending) return <Loader/>
  if (!subs.data.length) return <NoRecord name="订阅"/>
  return <div className="subscription-list">
    <Notice>所有线路仅作演示，流量直连，不提供真实代理。订阅链接仅在生成时显示一次。</Notice>
    {site?.orderingPaused && <Notice warn>本站已暂停新购、续费和加购。已有订阅仍按原约定生效。</Notice>}
    {plans.error && <Failure error={plans.error} retry={plans.refetch}/>}
    {subs.data.map(sub => {
      const plan = plans.data?.find(p => p.id === sub.planId)
      return <UsageCard sub={sub} plan={plan} paused={!!site?.orderingPaused} unavailable={plans.isSuccess && !plan} key={sub.id}/>
    })}
  </div>
}

function Orders({user, reviews}: {user: User; reviews?: (orderId: string) => void}) {
  const admin = !!reviews
  const [selected, setSelected] = useState('')
  const orders = useOrders(user, admin)
  if (orders.error) return <Failure error={orders.error} retry={orders.refetch}/>
  if (orders.isPending) return <Loader/>
  if (!orders.data.length) return <NoRecord name="订单" admin={admin}/>
  const columns: ColumnDef<Order>[] = [
    {header: '购买项目 / 订单号', id: 'item', accessorFn: o => `${o.planName} · ${kindText[o.kind]} ${o.id}`,
      cell: ({row: {original: o}}) => <>
        <RecordItem name={o.planName} kind={kindText[o.kind]} id={o.id}/>
        {reviewSummary(o) && <small className="order-exceptions" data-pending={o.reviewPending > 0}>
          异常款项 {reviewSummary(o)}
        </small>}
      </>},
    {header: '订单金额', accessorFn: o => money(o.amountMinor, o.currency)},
    admin ? {header: '线路', id: 'lines', cell: ({row}) => row.original.lines?.length ? <LineStatus lines={row.original.lines}/> : '—'}
      : {header: '下单时间', accessorFn: o => dateTime(o.createdAt)},
    {header: '状态', accessorKey: 'status', cell: ({row}) => <Status value={row.original.status}/>},
    {header: '操作', id: 'actions', cell: ({row: { original: o }}) =>
      reviews ? <div className="actions justify-end">
        <button className="text-link" onClick={() => setSelected(o.id)}>查看进度</button>
        {reviewSummary(o) && <button className="text-link" onClick={() => reviews(o.id)}>查看核对</button>}
        {isRetryable(o.status) && <button className="text-link"
          onClick={() => show({view: 'review', record: o, action: 'retry'})}>重新交付</button>}
      </div>
        : <ViewAction onClick={() => show({view: 'order', id: o.id})}>{o.status === 'pending' ? '去支付' : '详情'}</ViewAction>},
  ]
  const current = selected && orders.data.find(o => o.id === selected)
  return <>
    <Records rows={orders.data} columns={columns} placeholder="搜索订单号或购买项目" label={admin ? '全部订单' : '订单记录'}/>
    {admin && current && <AdminProgress user={user} order={current} close={() => setSelected('')}/>}
  </>
}

function AdminSubscriptions({user}: {user: User}) {
  const [target, setTarget] = useState<Subscription>()
  const subs = useSubscriptions(user, true)
  if (subs.error) return <Failure error={subs.error} retry={subs.refetch}/>
  if (subs.isPending) return <Loader/>
  if (!subs.data.length) return <NoRecord name="订阅" admin/>
  const columns: ColumnDef<Subscription>[] = [
    {header: '套餐 / 订阅号', id: 'item', accessorFn: s => `${s.planName} ${s.id}`,
      cell: ({row}) => <RecordItem name={row.original.planName} id={row.original.id}/>},
    {header: '已用 / 总量', accessorFn: s => `${formatGB(s.usedBytes)} / ${formatGB(s.totalBytes)}`,
      cell: ({row: {original: s}, getValue}) => <div>{String(getValue())}
        <small className={'usage-sampled' + (s.usageReview || s.usageStale ? ' warning' : '')}>
          {s.usageReview ? '计数回退，待核对' : s.usageStale ? '超过 24 小时未更新' : s.usageAt ? '采集于 ' + dateTime(s.usageAt) : '未采集'}
        </small>
      </div>},
    {header: '到期时间', accessorFn: s => dateTime(s.expiresAt)},
    {header: '状态', accessorKey: 'status', cell: ({row}) => <Status value={row.original.status}/>},
    {header: '操作', id: 'actions', cell: ({row: {original: s}}) =>
      ['active','paused','exhausted'].includes(s.status) ? <div className="actions justify-end">
        {user.role === 'admin' && canReportUsage(s) &&
          <button className="text-link" onClick={() => setTarget(s)}>录入用量</button>}
        <button className="text-link" onClick={() => show({view: 'review', record: s, action: s.status === 'paused' ? 'resume' : 'pause'})}>
          {s.status === 'paused' ? '恢复' : '暂停'}
        </button>
      </div> : '—'},
  ]
  return <>
    <Records rows={subs.data} columns={columns} placeholder="搜索订阅号或套餐" label="订阅管理"/>
    {target && user.role === 'admin' && <UsageReport sub={target} close={() => setTarget(undefined)}/>}
  </>
}

export function Account({page}: {page: AccountPage}) {
  const {data: user, error, isPending, refetch} = useSession()
  if (isPending) return <Loader/>
  if (error) return <Failure error={error} retry={refetch}/>
  const title = {
    subscriptions: '我的订阅', orders: '订单记录', admin: user?.role === 'support' ? '客服工作台' : '运营管理',
    notifications: '站内通知', security: '账户安全', tickets: '我的工单',
  }[page]
  return <div className="account-view">
    <header className="section-head">
      <h1>{title}</h1>
      {user && <button className="help-link" onClick={() => refresh()}><RefreshCw size={15}/>刷新</button>}
    </header>
    {!user ? <AccountWall/> : <>
      {page === 'admin' && (user.role === 'support'
        ? <Tickets key={'support-' + user.id} user={user} staff/>
        : <Admin key={user.id} user={user} orders={reviews => <Orders user={user} reviews={reviews}/>}
          subscriptions={<AdminSubscriptions user={user}/>}/>)}
      {page === 'orders' && <Orders user={user}/>}
      {page === 'subscriptions' && <Subscriptions user={user}/>}
      {page === 'notifications' && <Notifications user={user} key={user.id}/>}
      {page === 'security' && <Security user={user} key={user.id}/>}
      {page === 'tickets' && <Tickets user={user} key={user.id}/>}
    </>}
  </div>
}
