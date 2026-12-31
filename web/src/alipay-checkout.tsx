// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useEffect, useEffectEvent, useRef, useState } from 'react'
import { Monitor, QrCode, Smartphone } from 'lucide-react'
import { QRCodeSVG } from 'qrcode.react'
import { PaymentCheckWait, type Order } from './api/customer'
import type { CheckoutMethod, ScanPayment } from './checkout'
import { dateTime, money } from './domain'
import { Button, Failure } from './ui'
import './alipay-checkout.css'

const methods = [
  ['desktop', Monitor, '电脑网站支付'],
  ['wap', Smartphone, '手机网站支付'],
  ['qr', QrCode, '扫码支付'],
] as const

export function PaymentOptions({pending, select, live}: {live?: boolean; pending?: string; select: (method: CheckoutMethod) => void}) {
  return <fieldset className="payment-options" disabled={!!pending}>
    <legend>{live ? '支付宝正式支付' : '支付宝沙箱'}</legend>
    {methods.map(([method, Icon, name]) =>
      <Button key={method} variant="outline" disabled={!!pending} loading={pending === method} onClick={() => select(method)}>
        {pending !== method && <Icon size={19} aria-hidden/>}
        {name}
      </Button>)}
  </fieldset>
}

type ScanProps = {
  order: Pick<Order, 'planName' | 'amountMinor' | 'currency'>
  payment: ScanPayment
  checking: boolean
  error: Error | null
  check: () => void
  close: (expired: boolean) => void
}

export function ScanCheckout({order, payment, checking, error, check, close}: ScanProps) {
  const [attempts, setAttempts] = useState(0)
  const [cooling, setCooling] = useState(false)
  const nextCheck = useRef(0)
  const expiresAt = payment.expiresAt
  const failure = error && !(error instanceof PaymentCheckWait)
  const auto = !failure && attempts < 6

  function checkNow() {
    const now = Date.now()
    if (now >= expiresAt) return close(true)
    if (checking || now < nextCheck.current) return
    nextCheck.current = now + 5000
    setCooling(true)
    check()
  }

  // The order itself refreshes independently. Limit active Alipay lookups,
  // and keep them on the same cooldown as the manual button.
  const poll = useEffectEvent(() => {
    if (document.hidden || checking || cooling || !auto || Date.now() >= expiresAt) return
    setAttempts(n => n + 1)
    checkNow()
  })
  useEffect(() => {
    if (!auto) return
    const timer = window.setInterval(poll, 8000)
    return () => window.clearInterval(timer)
  }, [auto])
  useEffect(() => {
    if (!cooling) return
    const timer = window.setTimeout(() => setCooling(false), 5000)
    return () => window.clearTimeout(timer)
  }, [cooling])
  const expire = useEffectEvent(() => close(true))
  const discard = useEffectEvent(() => close(false))
  useEffect(() => {
    let timer: number
    function schedule() {
      const remaining = expiresAt - Date.now()
      if (remaining <= 0) return expire()
      timer = window.setTimeout(schedule, Math.min(remaining, 2_147_483_647))
    }
    schedule()
    const resume = () => { if (Date.now() >= expiresAt) expire() }
    document.addEventListener('visibilitychange', resume)
    window.addEventListener('pagehide', discard)
    return () => {
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', resume)
      window.removeEventListener('pagehide', discard)
    }
  }, [expiresAt])

  return <div className="scan-checkout">
    <div className="scan-summary">
      <span>{order.planName}</span>
      <b className="amount">{money(order.amountMinor, order.currency)}</b>
    </div>
    <QRCodeSVG value={payment.qrCode} role="img" aria-label={payment.live ? '支付宝正式支付二维码' : '支付宝沙箱支付二维码'}
      size={210} marginSize={4} level="M"/>
    <p className="subtext">有效期至 {dateTime(new Date(expiresAt).toISOString(), true)}</p>
    <div role="status" className="scan-status">
      {checking ? '正在查询支付结果…' : failure ? <Failure error={error}/> :
        !auto ? '自动查询已结束，请手动查询支付结果。' : error?.message || '等待扫码，付款后将自动查询结果。'}
    </div>
    <div className="actions">
      <Button variant="outline" onClick={() => close(false)}>关闭二维码</Button>
      <Button disabled={checking || cooling} loading={checking} onClick={checkNow}>查询支付结果</Button>
    </div>
    <p className="subtext">两次查单请间隔至少 5 秒。请勿重复付款。</p>
  </div>
}
