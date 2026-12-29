// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useRef, useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import {
  ArrowRight, CalendarDays, ChevronLeft, ChevronRight, KeyRound, Layers3, LockKeyhole,
  Plus, ReceiptText, RefreshCw, Search, SearchX, type LucideIcon,
} from 'lucide-react'
import { flexRender, getCoreRowModel, getFilteredRowModel, getPaginationRowModel, useReactTable, type ColumnDef } from '@tanstack/react-table'
import { refresh, useOrders, usePlans, useSession, useSubscriptions, type User, type Order, type Subscription, type Plan } from './api/client'
import { accessAllowed, canExtend, dateTime, formatGB, isRetryable, kindText, money, usage } from './domain'
import { show } from './overlay'
import { Button, Failure, LineStatus, Loader, Notice, Status, ViewAction } from './ui'
import './account.css'

type AccountPage = 'orders' | 'subscriptions' | 'admin'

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
  return <Empty icon={LockKeyhole} title="登录后查看账户信息" description="使用邮箱登录，即可管理订阅并查看订单记录。">
    <div className="actions">
      <Button onClick={() => show({view: 'auth', mode: 'login'})}>登录</Button>
      <Button variant="outline" onClick={() => show({view: 'auth', mode: 'register'})}>注册</Button>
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

function UsageCard({sub, plan}: {sub: Subscription; plan?: Plan}) {
  const {remaining, percent} = usage(sub.usedBytes, sub.totalBytes)
  return <article className="surface subscription">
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
      </section>
      <section className="routes">
        <div className="flex items-center justify-between gap-2"><h3>已关联线路</h3><small className="subtext">手动选线</small></div>
        {sub.lines?.length ? <LineStatus lines={sub.lines}/> : <p className="subtext mt-4">等待线路就绪</p>}
      </section>
    </div>
    {sub.status === 'paused' && <Notice warn>订阅已暂停，暂停期间有效期继续计算。请联系管理员确认状态。</Notice>}
    {sub.status === 'exhausted' && <Notice warn>流量已用尽。有效期内可加购流量或续费。</Notice>}
    <footer>
      <small className="subtext">更新于 {dateTime(sub.updatedAt)}</small>
      <div className="actions">
        {sub.status === 'expired' && <Button asChild><Link to="/">重新选购</Link></Button>}
        {canExtend(sub.status) && plan && <>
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
  const plans = usePlans()
  if (subs.error) return <Failure error={subs.error} retry={subs.refetch}/>
  if (subs.isPending) return <Loader/>
  if (!subs.data.length) return <NoRecord name="订阅"/>
  return <div className="subscription-list">
    <Notice>日本和美国线路仅作演示，流量直连，不提供真实代理。订阅链接仅在生成时显示一次。</Notice>
    {plans.error && <Failure error={plans.error} retry={plans.refetch}/>}
    {subs.data.map(sub => <UsageCard sub={sub} plan={plans.data?.find(p => p.id === 'duo')} key={sub.id}/>)}
  </div>
}

function Records<T extends {id: string}>({rows, columns, placeholder, label}: {
  rows: T[]; columns: ColumnDef<T>[]; placeholder: string; label: string
}) {
  const [search, setSearch] = useState('')
  const input = useRef<HTMLInputElement>(null)
  // This table consumes the mutable instance locally and is not memoized.
  // eslint-disable-next-line react-hooks/incompatible-library
  const table = useReactTable({
    data: rows, columns, getRowId: row => row.id,
    state: { globalFilter: search }, onGlobalFilterChange: setSearch,
    getCoreRowModel: getCoreRowModel(), getPaginationRowModel: getPaginationRowModel(),
    getFilteredRowModel: getFilteredRowModel(),
  })
  const count = table.getFilteredRowModel().rows.length
  return <div className="surface records">
    <div className="table-tools">
      <label>
        <Search size={15} aria-hidden/>
        <input ref={input} type="search" aria-label={placeholder} value={search} onChange={e => setSearch(e.target.value)} placeholder={placeholder}/>
      </label>
      <span role="status">共 {count} 条</span>
    </div>
    <table aria-label={label}>
      <thead>{table.getHeaderGroups().map(group => <tr key={group.id}>
        {group.headers.map(h => <th key={h.id} scope="col">{flexRender(h.column.columnDef.header, h.getContext())}</th>)}
      </tr>)}</thead>
      <tbody>{table.getRowModel().rows.map(row => <tr key={row.id}>
        {row.getVisibleCells().map(c => <td key={c.id} data-col={c.column.id} data-label={String(c.column.columnDef.header)}>
          {flexRender(c.column.columnDef.cell, c.getContext())}
        </td>)}
      </tr>)}</tbody>
    </table>
    {!count && <div className="record-empty">
      <SearchX size={20} aria-hidden/>
      <p>没有匹配的记录</p>
      <button className="text-link" onClick={() => { setSearch(''); input.current?.focus() }}>清空搜索</button>
    </div>}
    {table.getPageCount() > 1 && <nav className="pagination" aria-label={`${label}分页`}>
      <Button size="sm" variant="outline" disabled={!table.getCanPreviousPage()} onClick={() => table.previousPage()} aria-label="上一页"><ChevronLeft size={15}/></Button>
      <span aria-live="polite">第 {table.getState().pagination.pageIndex + 1} 页，共 {table.getPageCount()} 页</span>
      <Button size="sm" variant="outline" disabled={!table.getCanNextPage()} onClick={() => table.nextPage()} aria-label="下一页"><ChevronRight size={15}/></Button>
    </nav>}
  </div>
}

function RecordItem({name, kind, id}: {name: string; kind?: string; id: string}) {
  return <>
    <div className="record-title">{name}{kind && <span className="dimmed"> · {kind}</span>}</div>
    <span className="mono">{id}</span>
  </>
}

function Orders({user, admin}: {user: User; admin: boolean}) {
  const orders = useOrders(user, admin)
  if (orders.error) return <Failure error={orders.error} retry={orders.refetch}/>
  if (orders.isPending) return <Loader/>
  if (!orders.data.length) return <NoRecord name="订单" admin={admin}/>
  const columns: ColumnDef<Order>[] = [
    {header: '购买项目 / 订单号', id: 'item', accessorFn: o => `${o.planName} · ${kindText[o.kind]} ${o.id}`,
      cell: ({row: {original: o}}) => <RecordItem name={o.planName} kind={kindText[o.kind]} id={o.id}/>},
    {header: '订单金额', accessorFn: o => money(o.amountMinor, o.currency)},
    admin ? {header: '线路', id: 'lines', cell: ({row}) => row.original.lines?.length ? <LineStatus lines={row.original.lines}/> : '—'}
      : {header: '下单时间', accessorFn: o => dateTime(o.createdAt)},
    {header: '状态', accessorKey: 'status', cell: ({row}) => <Status value={row.original.status}/>},
    {header: '操作', id: 'actions', cell: ({row: { original: o }}) =>
      admin ? isRetryable(o.status) ?
        <ViewAction onClick={() => show({view: 'review', record: o, action: 'retry'})}>重新交付</ViewAction> : '—'
        : <ViewAction onClick={() => show({view: 'order', id: o.id})}>{o.status === 'pending' ? '去支付' : '详情'}</ViewAction>},
  ]
  return <Records rows={orders.data} columns={columns} placeholder="搜索订单号或购买项目" label={admin ? '全部订单' : '订单记录'}/>
}

function AdminSubscriptions({user}: {user: User}) {
  const subs = useSubscriptions(user, true)
  if (subs.error) return <Failure error={subs.error} retry={subs.refetch}/>
  if (subs.isPending) return <Loader/>
  if (!subs.data.length) return <NoRecord name="订阅" admin/>
  const columns: ColumnDef<Subscription>[] = [
    {header: '套餐 / 订阅号', id: 'item', accessorFn: s => `${s.planName} ${s.id}`,
      cell: ({row}) => <RecordItem name={row.original.planName} id={row.original.id}/>},
    {header: '已用 / 总量', accessorFn: s => `${formatGB(s.usedBytes)} / ${formatGB(s.totalBytes)}`},
    {header: '到期时间', accessorFn: s => dateTime(s.expiresAt)},
    {header: '状态', accessorKey: 'status', cell: ({row}) => <Status value={row.original.status}/>},
    {header: '操作', id: 'actions', cell: ({row: {original: s}}) =>
      ['active','paused','exhausted'].includes(s.status) ?
        <ViewAction onClick={() => show({view: 'review', record: s, action: s.status === 'paused' ? 'resume' : 'pause'})}>
          {s.status === 'paused' ? '恢复' : '暂停'}
        </ViewAction> : '—'},
  ]
  return <Records rows={subs.data} columns={columns} placeholder="搜索订阅号或套餐" label="订阅管理"/>
}

function Admin({user}: {user: User}) {
  const [tab, setTab] = useState<'orders'|'subs'>('orders')
  if (user.role !== 'admin') return <Notice warn>此页面仅限管理员使用。</Notice>
  return <>
    <div className="admin-tabs" role="group" aria-label="管理视图">
      <button aria-pressed={tab === 'orders'} onClick={() => setTab('orders')}><ReceiptText size={15} aria-hidden/>全部订单</button>
      <button aria-pressed={tab === 'subs'} onClick={() => setTab('subs')}><Layers3 size={15} aria-hidden/>订阅管理</button>
    </div>
    {tab === 'orders' ? <Orders user={user} admin/> : <AdminSubscriptions user={user}/>}
  </>
}

export function Account({page}: {page: AccountPage}) {
  const {data: user, error, isPending, refetch} = useSession()
  if (isPending) return <Loader/>
  if (error) return <Failure error={error} retry={refetch}/>
  const title = {subscriptions: '我的订阅', orders: '订单记录', admin: '运营管理'}[page]
  return <div className="account-view">
    <header className="section-head">
      <h1>{title}</h1>
      {user && <button className="help-link" onClick={() => refresh()}><RefreshCw size={15}/>刷新</button>}
    </header>
    {!user ? <AccountWall/> : page === 'admin' ? <Admin user={user}/> :
      page === 'orders' ? <Orders user={user} admin={false}/> : <Subscriptions user={user}/>}
  </div>
}
