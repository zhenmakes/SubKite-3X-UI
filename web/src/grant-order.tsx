// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useRef, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { operations, refresh, type Order } from './api/admin'
import { canGrant, deliveryName, kindText, money } from './domain'
import { orderTerms } from './billing'
import { reasonInput } from './plan-input'
import { Button, Details, Failure, Modal, Notice, Status } from './ui'

export function GrantOrder({order, current, close}: {order: Order; current?: Order; close: () => void}) {
  const [reason, setReason] = useState('')
  const [xuiDelivery, setXuiDelivery] = useState(!!order.xuiDelivery)
  const [confirmed, setConfirmed] = useState(false)
  const submitted = useRef(false)
  const valid = reasonInput.safeParse(reason)
  const selectable = order.kind === 'purchase' && !order.xuiDelivery && !!order.xuiTestPanel?.trim()
  const stale = !current || !canGrant(current) || current.ownerId !== order.ownerId ||
    current.xuiTestPanel !== order.xuiTestPanel || !!current.xuiDelivery !== !!order.xuiDelivery ||
    !!current.autoDelivery !== !!order.autoDelivery
  const grant = useMutation({
    // Never queue a grant for a later reconnect.
    networkMode: 'always',
    mutationFn: (reason: string) => operations.grant(order.id, reason, xuiDelivery),
    onSettled: () => { void refresh() },
  })
  return <Modal title="赠送权益" close={close} busy={grant.isPending}
    description="按下单时的套餐免费赠送，不收款、不计入实收。操作原因将记入审计日志。">
    <Details rows={[
      ['订单号', order.id],
      ['用户编号', order.ownerId],
      ['套餐', order.planName + ' · ' + kindText[order.kind]],
      ...orderTerms(order),
      ...(order.subscriptionId ? [['目标订阅', order.subscriptionId] as [string, string]] : []),
      ['线路', order.lines.map(line => line.name).join('、') || '暂无线路'],
      ['订单原价', money(order.amountMinor, order.currency)],
      ...(order.autoDelivery ? [['交付方式', deliveryName(order)] as [string, string]] : []),
      ...(xuiDelivery && order.xuiTestPanel ? [['测试主控', order.xuiTestPanel] as [string, string]] : []),
    ]}/>
    {grant.isSuccess ? <div className="grid gap-4">
      <p role="status" className="actions">已赠送权益 <Status value={grant.data.status}/></p>
      <p className="subtext">可在订单管理中查看交付进度。</p>
      <Button onClick={close}>完成</Button>
    </div> : grant.error || stale ? <div className="grid gap-4">
      {grant.error && <Failure error={grant.error}/>}
      <Notice warn>{!stale ? '未能确认操作结果。' : order.autoDelivery
        ? '订单状态或交付方式已变更。' : '订单状态或测试主控已变更。'}请返回列表核对最新进度，避免重复操作。</Notice>
      <Button onClick={close}>返回订单列表</Button>
    </div> : <form className="form-grid grid-cols-1" onSubmit={event => {
      event.preventDefault()
      if (!valid.success || !confirmed || submitted.current) return
      submitted.current = true
      grant.mutate(valid.data)
    }}>
      {selectable && <label className="field grid-cols-1">交付方式
        <select className="grant-delivery" value={xuiDelivery ? 'xui' : 'local'} disabled={grant.isPending}
          onChange={e => { setXuiDelivery(e.target.value === 'xui'); setConfirmed(false) }}>
          <option value="local">本地交付</option>
          <option value="xui">真实测试交付</option>
        </select>
      </label>}
      {order.autoDelivery
        ? <Notice warn>确认后将向 3X-UI 主控写入真实客户端配置。请核对用户、套餐与线路。</Notice>
        : xuiDelivery
        ? <Notice warn>仅限测试环境。确认后将向真实测试主控写入客户端配置，请核对目标主控和线路。</Notice>
        : <Notice>本地交付仅用于演示，流量直连，不会写入 3X-UI 主控。</Notice>}
      <div className="field grid-cols-1">
        <label htmlFor="grant-reason">操作原因</label>
        <textarea id="grant-reason" rows={2} required disabled={grant.isPending} value={reason}
          onChange={e => setReason(e.target.value)} placeholder="填写 2 至 300 字，请勿包含凭据" aria-invalid={!!reason && !valid.success}/>
        {reason && !valid.success && <small role="alert">{valid.error.issues[0].message}</small>}
      </div>
      <label className="flex items-start gap-2 text-sm cursor-pointer">
        <input className="mt-0.5 size-4 shrink-0 accent-(--accent)" type="checkbox" required disabled={grant.isPending}
          checked={confirmed} onChange={e => setConfirmed(e.target.checked)}/>
        {order.autoDelivery ? '确认免费赠送，并允许写入自动交付主控'
          : xuiDelivery ? '确认免费赠送，并允许写入测试主控' : '确认免费赠送，并在本地交付'}
      </label>
      <div className="actions justify-end">
        <Button variant="outline" disabled={grant.isPending} onClick={close}>取消</Button>
        <Button type="submit" disabled={!valid.success || !confirmed} loading={grant.isPending}>确认赠送</Button>
      </div>
    </form>}
  </Modal>
}
