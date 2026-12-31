// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { ScanSearch, Search } from 'lucide-react'
import { operations, refresh, ReviewConflict, useReviews, type PaymentReview, type User } from './api/admin'
import { dateTime } from './domain'
import { reasonInput } from './plan-input'
import { category, difference, nextReview, reviewAmount, reviewStates } from './review-text'
import { Button, Failure, Loader, Modal, Notice } from './ui'
import './reviews.css'

function Amounts({item}: {item: PaymentReview}) {
  const mismatch = item.expectedMinor !== item.receivedMinor || item.expectedCurrency !== item.receivedCurrency
  return <dl className="review-amounts">
    <div><dt>订单金额</dt><dd>{reviewAmount(item.expectedMinor, item.expectedCurrency)}</dd></div>
    <div><dt>回执金额</dt><dd>{reviewAmount(item.receivedMinor, item.receivedCurrency)}</dd></div>
    <div data-mismatch={mismatch}><dt>差异</dt><dd>{difference(item)}</dd></div>
  </dl>
}

function ConfirmReview({item, close}: {item: PaymentReview; close: () => void}) {
  const next = nextReview(item.state)
  const [reason, setReason] = useState('')
  const action = useMutation({
    mutationFn: (body: {action: string; reason: string}) =>
      operations.reviewPayment(item.id, {...body, revision: item.revision}),
    onSuccess: async () => { await refresh(); close() },
    onError: () => refresh(),
  })
  if (!next) return null
  const valid = reasonInput.safeParse(reason)
  const conflict = action.error instanceof ReviewConflict
  const returning = next.action === 'record_return'
  return <Modal title={next.title} close={close} busy={action.isPending}
    description={'核对单 #' + item.id + ' · ' + category(item.code) + ' · 订单 ' + item.orderId}>
    <form className="form-grid review-form" onSubmit={e => {
      e.preventDefault()
      if (valid.success && !conflict && !action.isPending) action.mutate({action: next.action, reason: valid.data})
    }}>
      <Amounts item={item}/>
      <Notice warn={returning}>{item.alipaySandbox || item.stripeSandbox
        ? '沙箱测试不涉及真实资金。此操作仅更新核对记录，不会发起退款。'
        : item.legacyPayment
        ? '这是历史模拟记录，不涉及实际资金。操作仅更新核对状态，不会发起退款。'
        : returning
          ? '请先确认已在线下完成退回，并填写核对依据。登记后不会发起退款，不影响已交付权益，确认后无法撤销。'
          : '请核对订单和回执信息。开始核对不会入账、交付或退回款项。'}</Notice>
      <label className="field">操作原因
        <textarea rows={3} value={reason} onChange={e => setReason(e.target.value)} aria-label="操作原因"
          placeholder="请填写 2 至 300 字，原因将记入审计日志" disabled={conflict || action.isPending}/>
        {reason && valid.error && <small role="alert">{valid.error.issues[0].message}</small>}
      </label>
      {conflict ? <Notice warn>核对状态已变化，请返回列表核对最新记录后再操作。</Notice>
        : action.error && <Failure error={action.error}/>}
      <div className="actions justify-end">
        <Button variant="outline" disabled={action.isPending} onClick={close}>{conflict ? '返回列表' : '取消'}</Button>
        <Button type="submit" loading={action.isPending} disabled={!valid.success || conflict}
          variant={returning ? 'danger' : 'primary'}>确认{next.title}</Button>
      </div>
    </form>
  </Modal>
}

function ReviewRow({item, choose}: {item: PaymentReview; choose: () => void}) {
  const next = nextReview(item.state)
  const state = reviewStates.find(([value]) => value === item.state)?.[1] ?? '待确认'
  const tone = item.state === 'open' ? 'attention' : item.state === 'checking' ? 'working' : 'off'
  return <article aria-label={'核对单 ' + item.id} className="review-row">
    <header>
      <span className={'status ' + tone}><i/>{state}</span>
      <h3>{category(item.code)}</h3><span>#{item.id}</span>
      {item.legacyPayment && <span>历史模拟记录</span>}
      {item.alipayLive && <span>支付宝正式支付</span>}
      {item.stripeLive && <span>Stripe 正式支付</span>}
      {item.epusdtLive && <span>EPUSDT 正式支付</span>}
      {item.alipaySandbox && <span>支付宝沙箱</span>}
      {item.stripeSandbox && <span>Stripe 沙箱</span>}
    </header>
    <p>{item.planName} <span className="mono">订单 {item.orderId}</span></p>
    <Amounts item={item}/>
    <div className="review-bottom">
      <time dateTime={item.createdAt}>收到 {dateTime(item.createdAt)}</time>
      {item.state !== 'open' && <time dateTime={item.updatedAt}>
        {item.state === 'returned' ? '登记退回' : '开始核对'} {dateTime(item.updatedAt)}
      </time>}
      {next && <Button variant="outline" size="sm" onClick={choose}>{next.title}</Button>}
    </div>
  </article>
}

export function PaymentReviews({user, initialOrderId}: {user: User; initialOrderId: string}) {
  const [state, setState] = useState('')
  const [orderId, setOrderId] = useState(initialOrderId)
  const [draft, setDraft] = useState(initialOrderId)
  const [target, setTarget] = useState<PaymentReview>()
  const list = useReviews(user, state, orderId)
  const items = list.data?.pages.flatMap(page => page.items) ?? []
  const pending = list.data?.pages.at(-1)?.pendingCount
  if (user.role !== 'admin') return <Notice warn>此页面仅限管理员使用。</Notice>
  return <div className="inbox reviews">
    <div className="inbox-tools">
      <div className="inbox-switch" role="group" aria-label="核对状态">
        {reviewStates.map(([key, label]) => <button key={key} aria-pressed={key === state}
          onClick={() => setState(key)}>{label}</button>)}
      </div>
      <form className="review-search" onSubmit={e => {
        e.preventDefault()
        if (orderId === draft.trim()) void list.refetch()
        else setOrderId(draft.trim())
      }}>
        <input type="search" placeholder="输入完整订单号" aria-label="完整订单号" value={draft}
          onChange={e => setDraft(e.target.value)} maxLength={128}/>
        <Button type="submit" variant="outline" size="sm"><Search size={14} aria-hidden/>查询</Button>
        {(state || draft || orderId) && <button type="button" className="help-link"
          onClick={() => { setDraft(''); setOrderId(''); setState('') }}>重置</button>}
      </form>
    </div>
    <div className="review-info">
      <span role="status">全站待处理 <strong>{pending ?? '—'}</strong> 笔</span>
      <span>含待核对和核对中。异常款项不计入实收，退回登记不会发起退款。</span>
      {orderId && <span>当前订单 {orderId}</span>}
    </div>
    {list.error && !list.isFetchNextPageError ? <Failure error={list.error} retry={list.refetch}/>
      : list.isPending ? <Loader/> : !items.length ? <section className="surface empty account-empty">
        <span className="empty-icon"><ScanSearch size={21} aria-hidden/></span>
        <h2>{state || orderId ? '没有符合条件的核对单' : '暂无异常款项'}</h2>
      </section> : <section className="surface inbox-feed" aria-label="付款核对记录">
        <ol>{items.map(item => <li key={item.id}><ReviewRow item={item} choose={() => setTarget(item)}/></li>)}</ol>
        {list.isFetchNextPageError && <Failure error={list.error} retry={() => list.fetchNextPage()}/>}
        {list.hasNextPage && !list.isFetchNextPageError && <footer>
          <Button size="sm" variant="plain" disabled={list.isFetching} loading={list.isFetchingNextPage}
            onClick={() => list.fetchNextPage()}>加载更多</Button>
        </footer>}
      </section>}
    {target && <ConfirmReview item={target} close={() => setTarget(undefined)}/>}
  </div>
}
