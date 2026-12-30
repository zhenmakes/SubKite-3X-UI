// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useEffect, useRef, useState } from 'react'
import { adminEntry } from './entry'
import { useNavigate, useRouterState } from '@tanstack/react-router'
import { ArrowLeft, ChevronRight, Headset, Layers3, MessagesSquare, Plus, ReceiptText, UserRound } from 'lucide-react'
import { query, TicketUnavailable, useTicket, useTicketContext, useTickets, type Ticket, type TicketDetail, type User } from './api/client'
import { dateTime } from './domain'
import { NewTicket, TicketEditor } from './ticket-editor'
import { ticketLocation } from './ticket-input'
import { Button, Failure, LineStatus, Loader, Notice, Status } from './ui'
import './tickets.css'

const filters = [
  ['', '全部'], ['waiting_staff', '待客服回复'], ['waiting_user', '待用户回复'], ['closed', '已关闭'],
]

function TicketStatus({status, staff}: {status: string; staff: boolean}) {
  const waiting = staff ? 'waiting_staff' : 'waiting_user'
  const tone = status === 'closed' ? 'off' : status === waiting ? 'attention' : 'working'
  return <span className={'status ' + tone}><i/>{filters.find(([key]) => key === status)?.[1] ?? '待确认'}</span>
}

function resourceName(ticket: Ticket) {
  if (ticket.resourceType === 'none') return '一般咨询'
  return (ticket.resourceType === 'order' ? '订单 ' : '订阅 ') + ticket.resourceId
}

export function Tickets({user, staff = false}: {user: User; staff?: boolean}) {
  const hash = useRouterState({select: state => state.location.hash})
  const navigate = useNavigate()
  const [adminView, setAdminView] = useState('')
  const [status, setStatus] = useState('')
  const current = staff ? adminView : hash
  const page = ticketLocation(current)
  const back = useRef<HTMLButtonElement>(null)
  const filter = useRef<HTMLDivElement>(null)
  const previous = useRef(current)
  const open = (next: string, replace = false) => {
    if (staff) setAdminView(next)
    else void navigate({to: '/tickets', hash: next, replace})
  }

  useEffect(() => {
    if (current) back.current?.focus()
    else if (previous.current) {
      filter.current?.querySelector<HTMLButtonElement>('button[aria-pressed=true]')?.focus()
    }
    previous.current = current
  }, [current])

  if (page.view !== 'list') return <div className="tickets">
    <button className="help-link ticket-back" ref={back} onClick={() => open('')}>
      <ArrowLeft size={15} aria-hidden/>返回工单列表
    </button>
    {page.view === 'new'
      ? !adminEntry && <NewTicket user={user} selection={page.selection} key={current} saved={({ticket}) => open('ticket-' + ticket.id, true)}/>
      : <Conversation key={page.id} user={user} staff={staff} id={page.id}/>}
  </div>

  return <div className="tickets">
    <div className="ticket-toolbar">
      <div className="inbox-switch ticket-filters" ref={filter} role="group" aria-label="工单筛选">
        {filters.map(([key, label]) => <button key={key} aria-pressed={key === status} onClick={() => setStatus(key)}>
          {label}
        </button>)}
      </div>
      {!staff && <Button size="sm" onClick={() => open('new')}><Plus size={15} aria-hidden/>新建工单</Button>}
    </div>
    <TicketList user={user} staff={staff} status={status} open={id => open('ticket-' + id)}/>
  </div>
}

function TicketList({user, staff, status, open}: {
  user: User; staff: boolean; status: string; open: (id: string) => void
}) {
  const list = useTickets(user, staff, status)
  const first = list.data?.pages[0]
  const items = list.data?.pages.flatMap(page => page.items) ?? []
  if (list.isPending) return <Loader/>
  if (list.error && !list.isFetchNextPageError) return <Failure error={list.error} retry={list.refetch}/>
  return <section className="surface inbox-feed ticket-list" aria-label="工单列表">
    <header className="ticket-toolbar">
      <span role="status">待我回复 <strong>{first?.waitingCount}</strong></span>
      <span>按最近更新排序</span>
    </header>
    {items.length ? <ol>{items.map(ticket => <li key={ticket.id}>
      <button type="button" className="ticket-row" onClick={() => open(ticket.id)}>
        <span className="ticket-summary"><strong>{ticket.subject}</strong><span>{resourceName(ticket)}</span></span>
        <time dateTime={ticket.updatedAt}>{dateTime(ticket.updatedAt)}</time>
        <TicketStatus status={ticket.status} staff={staff}/>
        <ChevronRight size={16} aria-hidden/>
      </button>
    </li>)}</ol> : <div className="empty account-empty">
      <span className="empty-icon"><MessagesSquare size={21} aria-hidden/></span>
      <div><h2>{status ? '没有符合条件的工单' : '暂无工单'}</h2>
        <p className="subtext">{status ? '可切换筛选条件查看其他工单。' : staff
          ? '用户提交的工单会显示在这里。' : '需要帮助时，可新建工单并关联订单或订阅。'}</p>
      </div>
    </div>}
    {list.isFetchNextPageError && <Failure error={list.error} retry={() => list.fetchNextPage()}/>}
    {list.hasNextPage && !list.isFetchNextPageError && <footer>
      <Button size="sm" variant="plain" disabled={list.isFetching} loading={list.isFetchingNextPage}
        onClick={() => list.fetchNextPage()}>加载更多</Button>
    </footer>}
  </section>
}

function TicketProgress({user, ticket}: {user: User; ticket: Ticket}) {
  const {data, error, refetch} = useTicketContext(user, ticket.id)
  const subscription = ticket.resourceType === 'subscription'
  const Icon = subscription ? Layers3 : ReceiptText
  const title = subscription ? '关联订阅进度' : '关联订单进度'
  return <aside className="ticket-progress" aria-label={title}>
    <h3><Icon size={16} aria-hidden/>{title}</h3>
    {error ? <Failure error={error} retry={refetch}/>
      : !data ? <p role="status" className="dimmed">正在获取进度…</p>
      : data.resourceType !== ticket.resourceType || data.resourceId !== ticket.resourceId
        ? <Notice warn>当前记录与工单不符，请刷新后重试。</Notice>
        : <>
          <div className="ticket-toolbar">
            <div className="actions"><strong>{data.planName}</strong><Status value={data.status}/></div>
            <div className="ticket-meta">
              {subscription && <span>到期时间 {data.expiresAt ? dateTime(data.expiresAt) : '尚未开始计时'}</span>}
              <span>{subscription ? '更新于' : '下单或付款于'} {dateTime(data.updatedAt)}</span>
            </div>
          </div>
          {data.lines.length ? <LineStatus lines={data.lines}/> : <p className="dimmed">暂无线路进度</p>}
        </>}
  </aside>
}

function Conversation({user, staff, id}: {user: User; staff: boolean; id: string}) {
  const detail = useTicket(user, staff, id)
  const latest = useRef<HTMLLIElement>(null)
  if (detail.isPending) return <Loader/>
  if (!detail.data) return <Failure error={detail.error} retry={detail.refetch}/>
  if (detail.error instanceof TicketUnavailable) return <Failure error={detail.error} retry={detail.refetch}/>
  const {ticket, messages} = detail.data
  const saved = (result: TicketDetail) => {
    const queryKey = ['ticket', user.id, staff, id]
    void query.cancelQueries({queryKey})
    query.setQueryData<TicketDetail>(queryKey, old =>
      old && old.ticket.revision <= result.ticket.revision ? result : old)
    requestAnimationFrame(() => latest.current?.focus())
  }
  return <section className="surface ticket-thread" aria-label="工单详情">
    <header>
      <div className="ticket-toolbar"><h2>{ticket.subject}</h2><TicketStatus status={ticket.status} staff={staff}/></div>
      <div className="ticket-meta"><span>工单编号 {ticket.id}</span><span>{resourceName(ticket)}</span></div>
    </header>
    {adminEntry && staff && ['order', 'subscription'].includes(ticket.resourceType) && <TicketProgress user={user} ticket={ticket}/>}
    <ol aria-label="沟通记录">
      {messages.map((message, index) => {
        const Icon = message.staff ? Headset : UserRound
        return <li key={message.revision} data-staff={message.staff} tabIndex={-1}
          ref={index === messages.length - 1 ? latest : undefined}>
          <span className="ticket-author"><Icon size={16} aria-hidden/></span>
          <div>
            <div className="ticket-meta">
              <strong>{message.staff ? '客服' : staff ? '用户' : '我'}</strong>
              {message.kind === 'closed' && <span>关闭了工单</span>}
              <time dateTime={message.createdAt}>{dateTime(message.createdAt)}</time>
            </div>
            <p>{message.body}</p>
          </div>
        </li>
      })}
    </ol>
    {detail.error && <Failure error={detail.error} retry={detail.refetch}/>}
    <TicketEditor ticket={ticket} user={user} staff={staff} blocked={detail.isFetching || detail.isError}
      reload={detail.refetch} saved={saved}/>
  </section>
}
