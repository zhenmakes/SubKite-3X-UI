// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useRef, useState } from 'react'
import { ChevronRight, RefreshCw, Undo2 } from 'lucide-react'
import { NoResponse, refresh, type Order, type User } from './api/client'
import { useAfterSales } from './api/after-sales'
import { adminEntry } from './entry'
import { dateTime, formatGB, money, orderSource } from './domain'
import { approvalMessage, compensation, compensationStatus, reasonError, refundText, showAfterSales,
  type Action, type AfterSales, type Refund, type Unit } from './after-sales'
import { Button, Details, Failure, Loader, Modal, Notice } from './ui'

const accessText: Record<Refund['access'], string> = {
  frozen: '交付与服务已冻结', unchanged: '无退款冻结', revoking: '正在回收权限', revoked: '权限已回收',
}

const actions: Record<Action, string> = {
  request: '申请全额退款', approve: '批准退款', reject: '驳回申请', check: '重新查询退款', compensate: '发放补偿',
}

export function ServiceLink({order, open}: {order: Order; open: () => void}) {
  if (!showAfterSales(order)) return null
  return <button type="button" className="service-link" onClick={open}>
    <Undo2 size={15} aria-hidden/>订单售后
    <span>{order.refundState ? refundText(order.refundState) : adminEntry ? '退款与补偿' : '查看详情'}</span>
    <ChevronRight size={15} aria-hidden/>
  </button>
}

type Draft = {action: Action; revision: number; live: boolean}

export function OrderService({user, order, close}: {user: User; order: Order; close: () => void}) {
  const {sales, update} = useAfterSales(user, order.id)
  const [draft, setDraft] = useState<Draft>()
  const data = sales.data
  const refund = data?.refund
  const amount = refund ? money(refund.amountMinor, refund.currency) : money(order.amountMinor, order.currency)
  const entry = orderSource(order)
  const live = !!order.paymentLive
  const revision = refund?.revision ?? 0
  const blocked = adminEntry && approvalMessage(refund)
  const back = () => { void refresh(); close() }
  const cancel = () => { update.reset(); setDraft(undefined) }
  const available: Action[] = []
  if (data?.canRequestRefund) available.push('request')
  if (adminEntry && refund?.state === 'requested') available.push('reject', 'approve')
  if (adminEntry && refund?.state === 'attention') available.push('check')
  if (adminEntry && data?.canCompensate) available.push('compensate')
  const stale = draft && (revision !== draft.revision || live !== draft.live || !available.includes(draft.action)
    || (draft.action === 'approve' && !!blocked))

  return <Modal key={draft?.action ?? 'summary'} title={draft ? actions[draft.action] : '订单售后'} description={order.planName + ' · ' + order.id}
    close={draft ? cancel : back} busy={update.isPending}>
    {sales.error && !data ? <Failure error={sales.error} retry={sales.refetch}/> : !data ? <Loader/> : <>
      <Details rows={[
        ...(adminEntry && order.ownerId ? [['用户编号', order.ownerId] as [string, string]] : []),
        ...(entry ? [['订单类型', entry] as [string, string]] : []),
        ...(refund || draft?.action === 'request' ? [['退款金额', amount] as [string, string]] : []),
        ...(refund ? [
          ['退款进度', refundText(refund.state)], ['服务权限', accessText[refund.access]],
          ['申请时间', dateTime(refund.createdAt, true)], ['最近更新', dateTime(refund.updatedAt, true)],
        ] as [string, string][] : []),
        ...(adminEntry && refund?.reason ? [['申请原因', refund.reason] as [string, string]] : []),
      ]}/>
      {sales.error && <Failure error={sales.error} retry={sales.refetch}/>}
      {draft ? <div className="grid gap-4">
        {update.error && <Failure error={update.error}/>}
        {stale ? <>
          <Notice warn>{blocked || '售后状态已变更，请核对最新记录后再操作。'}</Notice>
          <Button onClick={cancel}>查看最新记录</Button>
        </> : <ServiceForm draft={draft} amount={amount} update={update} cancel={cancel} disabled={!!sales.error || sales.isFetching}
          done={() => setDraft(undefined)}/>}
      </div> : <div className="grid gap-4">
        {blocked && <Notice warn={refund?.approvalBlock !== 'syncing'}>{blocked}</Notice>}
        {refund?.state === 'attention' && <Notice warn>{adminEntry
          ? '原退款结果待核实。请核对支付宝记录，仅重新查询原退款，避免重复退款。'
          : '退款结果正在人工核实，请勿重复申请。'}</Notice>}
        {refund?.state === 'refunded' && <Notice>{live
          ? '已全额退款，请在支付宝核对到账情况。' : '支付宝沙箱退款已完成，不涉及真实资金。'}</Notice>}
        {refund && ['failed', 'rejected'].includes(refund.state) &&
          <Notice warn>本次退款冻结已解除。若仍需处理，请通过工单跟进。</Notice>}
        {refund && ['approved', 'processing', 'verifying'].includes(refund.state) &&
          <Notice>后台正在处理退款，请等待最终结果，避免重复退款。</Notice>}
        {!refund && !data.canRequestRefund && <p className="subtext">本单暂不支持在线退款。仅符合条件的支付宝新购订单可申请整单退款。</p>}
        {data.canRequestRefund && <p className="subtext">可申请全额退款 {amount}。申请后将暂停本单交付与服务，等待审核。</p>}
        <Compensations items={data.compensations}/>
        {available.length > 0 && <div className="actions justify-end">
          {available.map(action => <Button key={action} variant={action === 'reject' || action === 'compensate' ? 'outline' : 'primary'}
            disabled={!!sales.error || sales.isFetching || (action === 'approve' && !!blocked)}
            onClick={() => { update.reset(); setDraft({action, revision, live}) }}>
            {actions[action]}
          </Button>)}
        </div>}
        <div className="actions justify-between">
          <Button variant="plain" size="sm" onClick={back}>返回订单</Button>
          <button type="button" className="help-link" disabled={sales.isFetching} onClick={() => sales.refetch()}>
            <RefreshCw size={14} className={sales.isFetching ? 'animate-spin' : ''} aria-hidden/>刷新售后
          </button>
        </div>
      </div>}
    </>}
  </Modal>
}

function Compensations({items}: {items: AfterSales['compensations']}) {
  if (!items.length) return null
  return <section className="compensations" aria-label="补偿记录">
    <h3>补偿记录</h3>
    <ul>{items.map(({createdAt, days, quotaBytes, reason, state}, index) => <li key={index}>
      <strong>{days ? '延长 ' + days + ' 天' : '增加 ' + formatGB(quotaBytes)}</strong>
      <span>{compensationStatus[state]}</span>
      <time dateTime={createdAt}>{dateTime(createdAt, true)}</time>
      {adminEntry && reason && <p>{reason}</p>}
    </li>)}</ul>
    {items.some(item => item.state === 'expired') &&
      <div className="mt-3"><Notice warn>已到期的补偿仍未确认交付，后台已停止重试。请通过工单核实实际到账情况。</Notice></div>}
  </section>
}

function ServiceForm({draft, amount, update, cancel, done, disabled}: {
  draft: Draft; amount: string; update: ReturnType<typeof useAfterSales>['update']
  cancel: () => void; done: () => void; disabled: boolean
}) {
  const {action, live, revision} = draft
  const [reason, setReason] = useState('')
  const [unit, setUnit] = useState<Unit>('days')
  const [value, setValue] = useState('')
  const [confirmed, setConfirmed] = useState(false)
  const [requestId] = useState(() => action === 'compensate' ? crypto.randomUUID() : '')
  const submitting = useRef(false)
  const real = action === 'approve' && live
  const grant = compensation(unit, value)
  const error = reasonError(reason)
  const valid = !error && (!real || confirmed) && (action !== 'compensate' || !!grant)
  const uncertain = update.error instanceof NoResponse
  const locked = update.isPending || uncertain
  const notes: Record<Action, string> = {
    request: '提交后立即冻结本单交付与服务。审核通过后按原渠道全额退款并收回权限，驳回后解除本次冻结。',
    approve: real ? '批准后将发起支付宝正式退款，成功后收回服务权限。请核对金额和用户。'
      : '批准后将发起支付宝沙箱退款并在成功后收回服务权限，不涉及真实资金。',
    reject: '驳回后将解除本次冻结，不再受理本单的在线退款申请。',
    check: '仅查询原退款的处理结果，不会再次发起退款。',
    compensate: unit === 'days' ? '按天延长本单关联订阅的有效期。续费时保留补偿天数。'
      : '为本单关联订阅增加流量。按月重置的套餐将在下次重置时清除剩余补偿流量。',
  }

  return <form className="form-grid grid-cols-1" onSubmit={event => {
    event.preventDefault()
    if (!valid || disabled || submitting.current) return
    const input = action === 'compensate' ? grant && {requestId, ...grant, reason: reason.trim()}
      : {action, revision, reason: reason.trim(), confirmLive: real && confirmed}
    if (!input) return
    submitting.current = true
    update.mutate(input, {onSuccess: done, onSettled: () => { submitting.current = false }})
  }}>
    <Notice warn={real || action === 'request'}>{notes[action]}</Notice>
    {action === 'compensate' && <>
      <div role="group" aria-label="补偿类型" className="actions">
        {(['days', 'GiB'] as const).map(option => <Button size="sm" key={option} aria-pressed={unit === option}
          variant={unit === option ? 'primary' : 'outline'} disabled={locked}
          onClick={() => { if (option !== unit) { setUnit(option); setValue('') } }}>
          {option === 'days' ? '延长时长' : '增加流量'}
        </Button>)}
      </div>
      <label className="field grid-cols-1">{unit === 'days' ? '补偿天数' : '补偿流量（GiB）'}
        <input inputMode="numeric" required disabled={locked} value={value} onChange={e => setValue(e.target.value)}
          placeholder={unit === 'days' ? '1 至 365 天' : '1 至 1024 GiB'} aria-invalid={!!value && !grant}/>
        {value && !grant && <small role="alert">请输入 1 至 {unit === 'days' ? 365 : 1024} 的整数。</small>}
      </label>
    </>}
    <div className="field grid-cols-1">
      <label htmlFor="service-reason">{action === 'request' ? '退款原因' : '操作原因'}</label>
      <textarea id="service-reason" rows={3} required disabled={locked} value={reason}
        onChange={e => setReason(e.target.value)} placeholder="填写 2 至 256 字，请勿包含凭据"
        aria-invalid={!!reason && !!error}/>
      {reason && error && <small role="alert">{error}</small>}
    </div>
    {real && <label className="flex items-start gap-2 text-sm cursor-pointer">
      <input className="mt-0.5 size-4 shrink-0 accent-(--accent)" type="checkbox" required disabled={locked}
        checked={confirmed} onChange={e => setConfirmed(e.target.checked)}/>
      确认原路退回真实款项 {amount}
    </label>}
    {uncertain && <Notice warn>操作结果尚未确认，请核对最新记录。重试将使用原申请信息。</Notice>}
    <div className="actions justify-end">
      <Button variant="outline" disabled={update.isPending} onClick={cancel}>返回</Button>
      <Button type="submit" variant={real ? 'danger' : 'primary'} disabled={!valid || disabled} loading={update.isPending}>
        {uncertain ? '重试原操作' : real ? '确认正式退款' : action === 'request' ? '提交申请' : '确认' + actions[action]}
      </Button>
    </div>
  </form>
}
