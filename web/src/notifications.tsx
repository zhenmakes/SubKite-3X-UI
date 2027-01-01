// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useRef, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ArrowRight, Bell, Check, CheckCheck, CircleAlert, CircleCheck, Layers3, MessagesSquare, ReceiptText, ShieldCheck, SlidersHorizontal } from 'lucide-react'
import { operations, query, useNotifications, type Notification, type User } from './api/customer'
import { dateTime } from './domain'
import { NotificationPreferences } from './notification-preferences'
import { notificationText } from './notification-text'
import { show } from './overlay'
import { Button, Failure, Loader } from './ui'
import './notifications.css'

type ReadAction = {id: string} | {throughId: string}

export function Notifications({user}: {user: User}) {
  const [unread, setUnread] = useState(false)
  const [preferences, setPreferences] = useState<'closed' | 'open' | 'saved'>('closed')
  const trigger = useRef<HTMLButtonElement>(null)
  const list = useNotifications(user, unread)
  const first = list.data?.pages[0]
  const items = list.data?.pages.flatMap(page => page.items) ?? []
  const latest = first?.items[0]?.id
  const filters = useRef<HTMLDivElement>(null)
  const rows = useRef<HTMLOListElement>(null)
  const mark = useMutation({
    mutationFn: (target: ReadAction) => 'id' in target
      ? operations.readNotification(target.id)
      : operations.readAllNotifications(target.throughId),
    onSuccess: async (_, target) => {
      const index = 'id' in target ? items.findIndex(item => item.id === target.id) : -1
      await query.invalidateQueries({queryKey: ['notifications', user.id]})
      requestAnimationFrame(() => {
        const row = rows.current?.children.item(index)
        const focus = row?.querySelector('article') ?? filters.current?.querySelector('button[aria-pressed=true]')
        if (focus instanceof HTMLElement) focus.focus()
      })
    },
  })
  const busy = mark.isPending || list.isFetching
  return <div className="inbox">
    <div className="inbox-tools">
      <div className="inbox-switch" role="group" aria-label="通知筛选" ref={filters}>
        {[false, true].map(value => <button key={String(value)} aria-pressed={value === unread}
          disabled={mark.isPending} onClick={() => { mark.reset(); setUnread(value) }}>
          {value ? '仅未读' : '全部'}
          {value && first && <span>{first.unreadCount}</span>}
        </button>)}
      </div>
      <div className="actions">
        <Button size="sm" variant="outline" disabled={busy || !latest || !first?.unreadCount}
          title="将当前最新通知及更早的通知标为已读"
          onClick={() => latest && mark.mutate({throughId: latest})}>
          <CheckCheck size={15} aria-hidden/>全部标为已读
        </Button>
        <Button ref={trigger} size="sm" variant="outline" aria-label="通知偏好" title="通知偏好" aria-haspopup="dialog"
          onClick={() => setPreferences('open')}>
          <SlidersHorizontal size={15} aria-hidden/><span>通知偏好</span>
        </Button>
      </div>
    </div>
    {preferences === 'open' && <NotificationPreferences user={user} key={user.id} close={saved => {
      setPreferences(saved ? 'saved' : 'closed')
      requestAnimationFrame(() => trigger.current?.focus())
    }}/>}
    {preferences === 'saved' && <p role="status" className="dimmed">通知偏好已保存。</p>}
    {mark.error && <Failure error={mark.error}/>}
    {list.error && !list.isFetchNextPageError && <Failure error={list.error} retry={list.refetch}/>}
    {list.isPending ? <Loader/> : first && (items.length ? <section className="surface inbox-feed" aria-label="通知列表">
      <ol ref={rows}>
        {items.map(item => <li key={item.id}>
          <NotificationItem item={item} busy={busy} read={() => mark.mutate({id: item.id})}/>
        </li>)}
      </ol>
      {list.isFetchNextPageError && <Failure error={list.error} retry={() => list.fetchNextPage()}/>}
      {list.hasNextPage && !list.isFetchNextPageError && <footer>
        <Button size="sm" variant="plain" disabled={busy} loading={list.isFetchingNextPage}
          onClick={() => list.fetchNextPage()}>加载更多</Button>
      </footer>}
    </section> : <section className="surface empty account-empty" role="status">
      <span className="empty-icon"><Bell size={21} aria-hidden/></span>
      <div>
        <h2>{unread ? '没有未读通知' : '暂无通知'}</h2>
        <p className="subtext">{unread ? '新通知会显示在这里。' : '订单状态、交付进度和订阅变动会显示在这里。'}</p>
      </div>
      {unread && <Button variant="outline" size="sm" onClick={() => setUnread(false)}>查看全部通知</Button>}
    </section>)}
  </div>
}

function NotificationItem({item, busy, read}: {item: Notification; busy: boolean; read: () => void}) {
  const {title, detail, resource, tone} = notificationText(item.kind)
  const icons = {order: ReceiptText, subscription: Layers3, security: ShieldCheck, ticket: MessagesSquare}
  const Icon = tone === 'attention' ? CircleAlert : tone === 'success' ? CircleCheck : resource ? icons[resource] : Bell
  return <article className="notification" aria-label={title} data-read={item.read} tabIndex={-1}>
    <div className={'notification-icon ' + tone}><Icon size={17} aria-hidden/></div>
    <div className="notification-content">
      <header>
        <h2>{title}</h2>
        <span>{item.read ? '已读' : '未读'}</span>
        <time dateTime={item.createdAt}>{dateTime(item.createdAt)}</time>
      </header>
      <p><strong>{item.label}</strong> · {detail}</p>
      <div className="actions">
        {resource === 'ticket' &&
          <Link to="/tickets" hash={'ticket-' + item.resourceId} className="text-link">查看工单 <ArrowRight size={14} aria-hidden/></Link>}
        {resource === 'security' &&
          <Link to="/security" className="text-link">查看账户安全 <ArrowRight size={14} aria-hidden/></Link>}
        {resource === 'order' &&
          <button className="text-link" onClick={() => show({view: 'order', id: item.resourceId})}>
            查看订单 <ArrowRight size={14} aria-hidden/>
          </button>}
        {resource === 'subscription' &&
          <Link to="/subscriptions" hash={'subscription-' + item.resourceId} className="text-link">
            查看订阅 <ArrowRight size={14} aria-hidden/>
          </Link>}
        {!item.read && <button className="help-link" disabled={busy} onClick={read}>
          <Check size={14} aria-hidden/>标为已读
        </button>}
      </div>
    </div>
  </article>
}
