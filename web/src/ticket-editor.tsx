// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useRef, useState, type FormEvent } from 'react'
import { LockKeyhole, Send } from 'lucide-react'
import { operations as customer } from './api/customer'
import { adminEntry } from './entry'
import {
  NoResponse, operations, query, refreshTickets, TicketConflict, TicketUnavailable, useOrders, useSubscriptions, useTickets,
  type Ticket, type TicketDetail, type User,
} from './api/client'
import { dateTime, kindText } from './domain'
import { privacyHint, ticketAttempt, ticketBody, ticketSubject, type Attempt } from './ticket-input'
import { Button, Failure, Notice } from './ui'

type EditorProps = {
  user: User
  saved: (detail: TicketDetail) => void
} & ({
  ticket: Ticket
  staff: boolean
  blocked: boolean
  reload: () => Promise<unknown>
} | {
  ticket?: never
  selection: string
  options: {resourceType: string; resourceId: string; label: string}[]
  loading: boolean
})

export function NewTicket({user, selection, saved}: {
  user: User; selection: string; saved: (detail: TicketDetail) => void
}) {
  const orders = useOrders(user)
  const subscriptions = useSubscriptions(user)
  const options = [
    ...(orders.data ?? []).map(order => ({
      resourceType: 'order', resourceId: order.id,
      label: '订单 · ' + order.planName + '（' + kindText[order.kind] + '） · ' + order.id,
    })),
    ...(subscriptions.data ?? []).map(sub => ({
      resourceType: 'subscription', resourceId: sub.id, label: '订阅 · ' + sub.planName + ' · ' + sub.id,
    })),
  ]
  return <section className="surface ticket-new" aria-labelledby="new-heading">
    <h2 id="new-heading">新建工单</h2>
    {orders.error && <Failure error={orders.error} retry={orders.refetch}/>}
    {subscriptions.error && <Failure error={subscriptions.error} retry={subscriptions.refetch}/>}
    <TicketEditor user={user} selection={selection} options={options} saved={saved}
      loading={orders.isPending || subscriptions.isPending}/>
  </section>
}

function RecentTickets({user}: {user: User}) {
  const list = useTickets(user, false, '')
  if (list.error) return <Failure error={list.error} retry={list.refetch}/>
  if (list.isPending) return <p role="status">正在核对最近工单…</p>
  const recent = list.data.pages[0].items.slice(0, 3)
  return <div className="subtext">
    {recent.length ? '最近更新的工单' : '当前没有工单。'}
    {recent.map(item => <p key={item.id}>{dateTime(item.updatedAt)} · {item.subject}</p>)}
  </div>
}

export function TicketEditor(props: EditorProps) {
  const {user, ticket} = props
  const [subject, setSubject] = useState('')
  const [selection, setSelection] = useState(ticket ? '' : props.selection)
  const [body, setBody] = useState('')
  const [close, setClose] = useState(false)
  const [busy, setBusy] = useState(false)
  const [validate, setValidate] = useState(false)
  const [warning, setWarning] = useState('')
  const [conflict, setConflict] = useState(false)
  const previous = useRef<Attempt>(undefined)
  const option = ticket ? undefined : props.options.find(o => o.resourceType + '-' + o.resourceId === selection)
  const unavailable = !!selection && !option
  const title = ticketSubject.safeParse(subject)
  const message = ticketBody.safeParse(body)

  function withRequestId<T extends Parameters<typeof ticketAttempt>[0]>(input: T) {
    previous.current = ticketAttempt(input, previous.current)
    return {...input, requestId: previous.current.requestId}
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || unavailable || (ticket && (props.blocked || ticket.status === 'closed'))) return
    if (query.getQueryData<User>(['me'])?.id !== user.id) return
    const form = event.currentTarget
    setWarning('')
    setValidate(true)
    if (!ticket && !title.success) return form.querySelector('input')?.focus()
    if (!message.success) return form.querySelector('textarea')?.focus()

    setBusy(true)
    setConflict(false)
    try {
      let result: TicketDetail
      if (ticket) {
        result = await operations.replyTicket(ticket.id, withRequestId({body: message.data, close, revision: ticket.revision}))
      } else if (!adminEntry) {
        result = await customer.createTicket(withRequestId({
          body: message.data, subject: title.data!, resourceType: option?.resourceType ?? 'none', resourceId: option?.resourceId ?? '',
        }))
      } else return
      if (query.getQueryData<User>(['me'])?.id !== user.id) return
      void refreshTickets(user)
      if (!form.isConnected) return
      previous.current = undefined
      setValidate(false)
      setBody('')
      setClose(false)
      props.saved(result)
    } catch (error) {
      if (!form.isConnected || query.getQueryData<User>(['me'])?.id !== user.id) return
      if (error instanceof TicketConflict) {
        previous.current = undefined
        void refreshTickets(user)
        if (ticket) await props.reload()
        setConflict(true)
      } else if (error instanceof TicketUnavailable && ticket) {
        await props.reload()
        setWarning(error.message)
      } else if (error instanceof NoResponse) {
        setWarning('未收到服务器响应，草稿已保留。请检查网络后直接重试。')
      } else {
        setWarning(error instanceof Error ? error.message : '提交失败，请稍后重试。')
      }
    } finally {
      setBusy(false)
    }
  }

  if (ticket && ticket.status === 'closed') return <footer className="ticket-closed">
    <Notice>此工单已关闭，不能再回复。{!props.staff && '如需继续咨询，请新建工单。'}</Notice>
    {body && <>
      <Notice warn>工单已更新，草稿已保留。离开页面前可复制以下内容。</Notice>
      <label className="field">未发送的草稿<textarea readOnly value={body}/></label>
    </>}
  </footer>

  return <form className="ticket-editor form-grid" onSubmit={submit} autoComplete="off" aria-busy={busy}>
    {!ticket && <>
      <label className="field">工单主题
        <input value={subject} onChange={e => setSubject(e.target.value)} disabled={busy} aria-label="工单主题"
          aria-invalid={validate && !title.success} placeholder="用一句话概括问题，2 至 80 字"/>
        {validate && title.error && <small role="alert">{title.error.issues[0].message}</small>}
      </label>
      <label className="field">关联项目（可选）
        <select aria-label="关联项目" value={selection} onChange={e => setSelection(e.target.value)}
          aria-invalid={unavailable && !props.loading} disabled={busy}>
          <option value="">不关联订单或订阅</option>
          {unavailable && <option disabled value={selection}>{props.loading ? '正在加载…' : '关联项目不可用'}</option>}
          {props.options.map(o => <option key={o.resourceType + o.resourceId} value={o.resourceType + '-' + o.resourceId}>{o.label}</option>)}
        </select>
        {unavailable && !props.loading && <small role="alert">找不到该项目，请重新选择或取消关联。</small>}
      </label>
    </>}
    <div className="field">
      <div className="ticket-toolbar">
        <label htmlFor="ticket-body">{ticket ? '回复内容' : '问题描述'}</label>
        <span className="ticket-counter">{[...body.trim()].length} / 2000</span>
      </div>
      <textarea id="ticket-body" value={body} onChange={e => setBody(e.target.value)} rows={ticket ? 4 : 7}
        placeholder={ticket ? '请填写回复或关闭原因，至少 2 个字' : '请说明遇到的问题、发生时间和已尝试的操作'}
        disabled={busy} aria-invalid={validate && !message.success} aria-describedby="ticket-privacy"/>
      {validate && message.error && <small role="alert">{message.error.issues[0].message}</small>}
      <p id="ticket-privacy"><LockKeyhole size={14} aria-hidden/>{privacyHint}</p>
    </div>
    {warning && <Notice warn>{warning}</Notice>}
    {conflict && <>
      <Notice warn>{ticket ? '工单已更新，草稿已保留。请核对最新消息后再提交。'
        : '请求发生冲突，草稿已保留。请核对最近工单，确认没有重复后再提交。'}</Notice>
      {!ticket && <RecentTickets user={user}/>}
    </>}
    <div className="ticket-toolbar ticket-send">
      {ticket && <label><input type="checkbox" checked={close} disabled={busy}
        onChange={e => setClose(e.target.checked)} aria-label="同时关闭工单"/>同时关闭工单<span>关闭后无法再回复</span></label>}
      <Button type="submit" loading={busy} disabled={unavailable || (ticket && props.blocked)}>
        {!busy && <Send size={15} aria-hidden/>}{ticket ? close ? '回复并关闭' : '发送回复' : '提交工单'}
      </Button>
    </div>
  </form>
}
