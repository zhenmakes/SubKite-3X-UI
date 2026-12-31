// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useRef, useState } from 'react'
import { ChevronDown, Columns2 } from 'lucide-react'
import type { Plan } from './api/client'
import { deliveryName, formatGB, money } from './domain'
import { periodName } from './billing'
import { Button, Modal } from './ui'
import './plan-comparison.css'

function LineNames({plan}: {plan: Plan}) {
  const list = <ol>{plan.lines.map(name => <li key={name}>{name}</li>)}</ol>
  if (plan.lines.length <= 3 && plan.lines.join('').length <= 36) return list
  return <details>
    <summary>共 {plan.lines.length} 条 <ChevronDown aria-hidden size={14}/></summary>
    {list}
  </details>
}

type ComparisonProps = {plans: Plan[]; current: Plan; choose: (id: string) => void}

export function PlanComparison({plans, current, choose}: ComparisonProps) {
  const trigger = useRef<HTMLButtonElement>(null)
  const [target, setTarget] = useState<string | null>(null)
  const alternatives = plans.filter(plan => plan.id !== current.id)
  const other = alternatives.find(plan => plan.id === target) ?? alternatives[0]
  if (!other) return null
  const pair = [current, other]
  const close = () => {
    setTarget(null)
    requestAnimationFrame(() => trigger.current?.focus({preventScroll: true}))
  }
  return <>
    <div className="compare-bar">
      <h2>选择套餐</h2>
      <Button ref={trigger} variant="outline" size="sm" aria-haspopup="dialog" onClick={() => setTarget(other.id)}>
        <Columns2 size={15} aria-hidden/>比较套餐
      </Button>
    </div>
    {target !== null && <Modal title="比较套餐" description="选定后在首页查看套餐详情，不会自动下单。" close={close}>
      <div className="plan-comparison">
        {alternatives.length > 1 && <label>对比套餐
          <select value={other.id} onChange={event => setTarget(event.target.value)}>
            {alternatives.map(plan => <option key={plan.id} value={plan.id}>{plan.name}</option>)}
          </select>
        </label>}
        <table aria-label="套餐对比">
          <thead><tr>
            <th scope="col">套餐</th>
            <th scope="col"><span>当前选择</span>{current.name}</th>
            <th scope="col"><span>对比套餐</span>{other.name}</th>
          </tr></thead>
          <tbody>
            <tr><th scope="row">价格</th>{pair.map(p => <td key={p.id}>{p.periods?.length
              ? <ol>{p.periods.map(period => <li key={period.months}>{periodName[period.months]} <strong>{money(period.priceMinor, p.currency)}</strong></li>)}</ol>
              : <strong>{money(p.priceMinor, p.currency)}</strong>}</td>)}</tr>
            <tr><th scope="row">有效期</th>{pair.map(p => <td key={p.id}>{p.periods?.length
              ? p.periods.map(period => period.months).join(' / ') + ' 个月' : p.days + ' 天'}</td>)}</tr>
            <tr><th scope="row">共享流量</th>{pair.map(p => <td key={p.id}>{formatGB(p.quotaBytes)}{p.periods?.length ? '/月' : ''}</td>)}</tr>
            <tr><th scope="row">加购价格</th>{pair.map(p => <td key={p.id}>{money(p.topupMinor, p.currency)}</td>)}</tr>
            <tr><th scope="row">加购容量</th>{pair.map(p => <td key={p.id}>{formatGB(p.topupBytes)}
              {!!p.periods?.length && <div className="subtext text-xs">仅当期有效</div>}</td>)}</tr>
            <tr><th scope="row">交付方式</th>{pair.map(p => <td key={p.id}>{deliveryName(p)}</td>)}</tr>
            <tr><th scope="row">套餐线路</th>{pair.map(p => <td key={p.id}><LineNames plan={p}/></td>)}</tr>
          </tbody>
        </table>
        <div className="actions">
          <Button variant="outline" onClick={close}>保留当前</Button>
          <Button onClick={() => { choose(other.id); close() }}>选择对比套餐</Button>
        </div>
      </div>
    </Modal>}
  </>
}
