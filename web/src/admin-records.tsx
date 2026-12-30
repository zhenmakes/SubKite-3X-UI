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
import { dateTime, formatGB, isRetryable } from './domain'
import { AdminProgress } from './order-timeline'
import { canReportUsage } from './usage-input'
import { UsageReport } from './usage-report'
import { reviewSummary } from './review-text'
import { NoRecord, Orders } from './record-lists'
import { Records, RecordItem } from './records'
import { Button, Failure, Loader, Modal, Notice, Status } from './ui'

type ReviewTarget = {action: 'retry' | 'pause' | 'resume'; record: Subscription | Order}

export function AdminOrders({user, reviews}: {user: User; reviews: (id: string) => void}) {
  const [selected, setSelected] = useState('')
  const [target, setTarget] = useState<ReviewTarget>()
  return <>
    <Orders user={user} actions={o => <div className="actions justify-end">
      <button className="text-link" onClick={() => setSelected(o.id)}>查看进度</button>
      {reviewSummary(o) && <button className="text-link" onClick={() => reviews(o.id)}>查看核对</button>}
      {isRetryable(o.status) && <button className="text-link"
        onClick={() => setTarget({record: o, action: 'retry'})}>重新交付</button>}
    </div>} detail={rows => {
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
        <button className="text-link" onClick={() => setReview({record: s, action: s.status === 'paused' ? 'resume' : 'pause'})}>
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
    onSuccess: () => refresh(),
  })
  const title = { retry: '重新交付', pause: '暂停订阅', resume: '恢复订阅' }[action]
  return <Modal close={hide} title={title} description={`${record.planName} · ${record.id}`} busy={operation.isPending}>
    {operation.isSuccess ? <div className="grid gap-5">
      <div className="flex gap-2 items-center"><CircleCheck className="ready"/>操作已提交 <Status value={operation.data.status}/></div>
      <Button onClick={hide}>完成</Button>
    </div> : <form className="form-grid" onSubmit={e => {e.preventDefault(); if(reason.trim()) operation.mutate()}}>
      <Notice>{action === 'retry' ? '沿用原订单的权益，请先确认订单需要重新交付。' : '此操作会更改用户订阅状态，原因将记入审计记录。'}</Notice>
      <label className="field">操作原因
        <textarea rows={3} required maxLength={300} value={reason} onChange={e => setReason(e.target.value)} placeholder="请填写核对结果与操作原因" />
      </label>
      {operation.error && <Failure error={operation.error}/>}
      <Button type="submit" variant={action === 'pause' ? 'danger' : 'primary'} loading={operation.isPending} disabled={!reason.trim()}>确认{title}</Button>
    </form>}
  </Modal>
}
