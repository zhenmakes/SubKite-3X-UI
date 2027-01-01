// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { CircleCheck } from 'lucide-react'
import { operations, refresh, useSubscriptions, type Order, type Subscription, type User } from './api/admin'
import { canGrant, dateTime, deliveryName, formatGB, isRetryable } from './domain'
import { AdminProgress } from './order-timeline'
import { blocksDelivery } from './after-sales'
import { GrantOrder } from './grant-order'
import { canReportUsage } from './usage-input'
import { UsageReport } from './usage-report'
import { reviewSummary } from './review-text'
import { NoRecord, Orders } from './record-lists'
import { Records, RecordItem } from './records'
import { Button, Failure, Loader, Modal, Notice, Status } from './ui'

type ReviewTarget = {action: 'retry' | 'pause' | 'resume'; record: Subscription | Order}

export function AdminOrders({user, reviews}: {user: User; reviews: (id: string) => void}) {
  const [selected, setSelected] = useState('')
  const [gift, setGift] = useState<Order>()
  const [target, setTarget] = useState<ReviewTarget>()
  return <>
    <Orders user={user} actions={o => <div className="actions justify-end">
      <button className="text-link" onClick={() => setSelected(o.id)}>查看进度</button>
      {user.role === 'admin' && canGrant(o) &&
        <button className="text-link" onClick={() => setGift(o)}>赠送权益</button>}
      {reviewSummary(o) && <button className="text-link" onClick={() => reviews(o.id)}>查看核对</button>}
      {isRetryable(o.status) && !blocksDelivery(o.refundState) && <button className="text-link"
        onClick={() => setTarget({record: o, action: 'retry'})}>重新交付</button>}
    </div>} detail={rows => {
      if (gift) return <GrantOrder order={gift} current={rows.find(o => o.id === gift.id)}
        close={() => setGift(undefined)}/>
      const current = selected && rows.find(o => o.id === selected)
      return current && <AdminProgress user={user} order={current} close={() => setSelected('')}/>
    }}/>
    {target && <Review {...target} hide={() => setTarget(undefined)}/>}
  </>
}

export function AdminSubscriptions({user}: {user: User}) {
  const [target, setTarget] = useState<Subscription>()
  const [review, setReview] = useState<ReviewTarget>()
  const subs = useSubscriptions(user)
  if (subs.error) return <Failure error={subs.error} retry={subs.refetch}/>
  if (subs.isPending) return <Loader/>
  if (!subs.data.length) return <NoRecord name="订阅"/>
  const columns: ColumnDef<Subscription>[] = [
    {header: '套餐 / 订阅号', id: 'item', accessorFn: s => `${s.planName} ${s.id} ${deliveryName(s)}`,
      cell: ({row: {original: s}}) => <>
        <RecordItem name={s.planName} id={s.id}/>
        {s.xuiDelivery && <small className="usage-sampled">{deliveryName(s)} · 共享额度</small>}
      </>},
    {header: '已用 / 总量', accessorFn: s => `${formatGB(s.usedBytes)} / ${formatGB(s.totalBytes)}`,
      cell: ({row: {original: s}, getValue}) => <div>{String(getValue())}
        {s.monthlyQuotaBytes && <small className="usage-sampled">本期用量 · 每月 {formatGB(s.monthlyQuotaBytes)}</small>}
        {s.xuiDelivery && <small className="usage-sampled">主控汇总用量</small>}
        <small className={'usage-sampled' + (s.usageReview || s.usageStale ? ' warning' : '')}>
          {s.usageReview ? '计数回退，待核对' : s.usageStale ? '超过 24 小时未更新' : s.usageAt ? '采集于 ' + dateTime(s.usageAt) : '未采集'}
        </small>
      </div>},
    {header: '到期时间', accessorFn: s => dateTime(s.expiresAt),
      cell: ({row: {original: s}}) => <>{dateTime(s.expiresAt)}
        {s.nextResetAt && <small className="usage-sampled">下次重置 {dateTime(s.nextResetAt)}</small>}
      </>},
    {header: '状态', accessorKey: 'status', cell: ({row: {original: s}}) => <>
      <Status value={s.status}/>
      {s.refundHold && <small className="usage-sampled warning">退款停用</small>}
      {s.xuiSyncPending && <small className="usage-sampled warning">等待主控同步</small>}
    </>},
    {header: '操作', id: 'actions', cell: ({row: {original: s}}) =>
      !s.refundHold && ['active','paused','exhausted'].includes(s.status) ? <div className="actions justify-end">
        {user.role === 'admin' && canReportUsage(s) &&
          <button className="text-link" onClick={() => setTarget(s)}>录入用量</button>}
        <button className="text-link" disabled={!!s.xuiDelivery && s.usageReview && s.status === 'paused'}
          title={s.xuiDelivery && s.usageReview ? '主控读数恢复后才能恢复订阅' : undefined}
          onClick={() => setReview({record: s, action: s.status === 'paused' ? 'resume' : 'pause'})}>
          {s.status === 'paused' ? '恢复' : '暂停'}
        </button>
      </div> : '—'},
  ]
  return <>
    <Records rows={subs.data} columns={columns} placeholder="搜索订阅号或套餐" label="订阅管理"/>
    {review && <Review {...review} hide={() => setReview(undefined)}/>}
    {target && user.role === 'admin' && <UsageReport sub={target} close={() => setTarget(undefined)}/>}
  </>
}

function Review({action, record, hide}: ReviewTarget & {hide: () => void}) {
  const [reason, setReason] = useState('')
  const operation = useMutation<Order | Subscription, Error>({
    mutationFn: () => operations[action](record.id, reason.trim()),
    networkMode: 'always',
    onSuccess: () => refresh(),
  })
  const title = { retry: '重新交付', pause: '暂停订阅', resume: '恢复订阅' }[action]
  return <Modal close={hide} title={title} description={`${record.planName} · ${record.id}`} busy={operation.isPending}>
    {operation.isSuccess ? <div className="grid gap-5">
      <div className="flex gap-2 items-center"><CircleCheck className="ready"/>操作已提交 <Status value={operation.data.status}/></div>
      {'xuiSyncPending' in operation.data && operation.data.xuiSyncPending &&
        <Notice warn>状态变更正在等待主控同步，真实客户端可能仍沿用原状态。</Notice>}
      <Button onClick={hide}>完成</Button>
    </div> : <form className="form-grid" onSubmit={e => {e.preventDefault(); if(reason.trim()) operation.mutate()}}>
      <Notice>{action === 'retry' ? '沿用原订单的权益，请先确认订单需要重新交付。' : '此操作会更改用户订阅状态，原因将记入审计记录。'}</Notice>
      {record.xuiDelivery && <Notice warn>{action === 'retry'
        ? <>重新交付会再次向{record.autoDelivery ? '自动交付主控' : '真实测试主控'}写入客户端配置。</>
        : <>{title}会同步到{record.autoDelivery ? '自动交付主控' : '测试主控'}，影响真实客户端的连接。</>}</Notice>}
      <label className="field">操作原因
        <textarea rows={3} required maxLength={300} value={reason} onChange={e => setReason(e.target.value)} placeholder="请填写核对结果与操作原因" />
      </label>
      {operation.error && <Failure error={operation.error}/>}
      <Button type="submit" variant={action === 'pause' ? 'danger' : 'primary'} loading={operation.isPending} disabled={!reason.trim()}>确认{title}</Button>
    </form>}
  </Modal>
}
