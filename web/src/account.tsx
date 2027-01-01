// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useEffect } from 'react'
import { Link, useRouterState } from '@tanstack/react-router'
import { CalendarDays, LockKeyhole, Plus, RefreshCw } from 'lucide-react'
import { Empty, NoRecord, Orders } from './record-lists'
import { Notifications } from './notifications'
import { Security } from './security'
import { Tickets } from './tickets'
import { SubscriptionLinks } from './subscription-links'
import { refresh, usePlans, useSession, useSite, useSubscriptions, type User, type Subscription, type Plan } from './api/client'
import { canExtend, dateTime, deliveryName, formatGB, usage, waitingForPanel } from './domain'
import { show } from './overlay'
import { Button, Failure, LineStatus, Loader, Notice, Status, ViewAction } from './ui'
import './account.css'
import './usage.css'
import './reviews.css'

type AccountPage = 'orders' | 'subscriptions' | 'notifications' | 'security' | 'tickets'

function AccountWall() {
  const {data: site} = useSite()
  return <Empty icon={LockKeyhole} title="登录后查看账户信息" description="使用邮箱登录，即可管理订阅并查看订单记录。">
    <div className="actions">
      <Button onClick={() => show({view: 'auth', mode: 'login'})}>登录</Button>
      {site?.registrationEnabled && <Button variant="outline" onClick={() => show({view: 'auth', mode: 'register'})}>注册</Button>}
    </div>
  </Empty>
}

function UsageCard({sub, plan, unavailable, paused}: {sub: Subscription; paused: boolean; plan?: Plan; unavailable: boolean}) {
  const {remaining, percent} = usage(sub.usedBytes, sub.totalBytes)
  return <article className="surface subscription" id={'subscription-' + sub.id} tabIndex={-1}>
    <header>
      <div className="flex flex-wrap items-center gap-3">
        <h2>{sub.planName}</h2><Status value={sub.status}/>
        {sub.xuiDelivery && <span className="status working">{deliveryName(sub)}</span>}
      </div>
      <span className="subscription-id">订阅号 <span className="mono">{sub.id}</span></span>
    </header>
    <div className="subscription-grid">
      <section aria-label="流量和有效期">
        <dl className="quota">
          <div>
            <dt>{sub.monthlyQuotaBytes && '本期'}剩余流量</dt>
            <dd className="number">{remaining}</dd>
          </div>
          <div className="expiry">
            <dt><CalendarDays size={14} aria-hidden/>到期时间</dt>
            <dd>{dateTime(sub.expiresAt)}</dd>
          </div>
        </dl>
        <div className="meter" role="meter" aria-valuenow={percent} aria-label="已用流量百分比" aria-valuemin={0} aria-valuemax={100}>
          <div style={{width: `${percent}%`}}/>
        </div>
        <div className="meter-labels"><span>已用 {formatGB(sub.usedBytes)} · {percent}%</span><span>共 {formatGB(sub.totalBytes)}</span></div>
        {sub.monthlyQuotaBytes && <p className="usage-sampled">
          每月 {formatGB(sub.monthlyQuotaBytes)} · {sub.nextResetAt
            ? <>下次重置 <time dateTime={sub.nextResetAt}>{dateTime(sub.nextResetAt)}</time></>
            : sub.status === 'expired' ? '已到期' : '到期前不再重置'}
        </p>}
        <p className="usage-sampled">{sub.usageAt ? <>可信采集时间 <time dateTime={sub.usageAt}>{dateTime(sub.usageAt)}</time></>
          : sub.xuiDelivery ? '主控汇总用量尚未采集' : '模拟用量尚未采集'}</p>
      </section>
      <section className="routes">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3>已关联线路</h3>
          <small className="subtext">{sub.xuiDelivery ? '共享额度 · 主控汇总用量' : '手动选线 · 累计模拟用量'}</small>
        </div>
        {sub.lines?.length ? <LineStatus lines={sub.lines} counters={sub.xuiDelivery ? undefined : sub.usageCounters}/>
          : <p className="subtext mt-4">等待线路就绪</p>}
      </section>
    </div>
    {sub.xuiDelivery && !sub.refundHold && <Notice>订阅链接可下载真实客户端配置，{sub.autoDelivery ? '请勿转发' : '仅限测试'}。暂停或恢复订阅会影响客户端连接。</Notice>}
    {waitingForPanel(sub) && <Notice warn>{sub.usageReview ? '主控计数回退，已保留上次可信读数，请联系管理员核对。'
      : '状态变更正在等待主控同步，真实客户端可能仍沿用原状态。'}暂时无法下载、续费或加购。</Notice>}
    {!sub.xuiDelivery && sub.usageReview && <Notice warn>最近一次核对{sub.usageCheckedAt && '（' + dateTime(sub.usageCheckedAt) + '）'}
      发现线路计数回退。整批读数未计入用量，当前仍显示最后可信读数。</Notice>}
    {sub.usageStale && <Notice warn>可信用量已超过 24 小时未更新，请留意后续采集结果。</Notice>}
    {sub.refundHold ? <Notice warn>本订阅因退款停止服务。可在订单售后查看退款进度与服务权限。</Notice>
      : sub.status === 'paused' && <Notice warn>订阅已暂停，暂停期间有效期继续计算。请联系管理员确认状态。</Notice>}
    {unavailable && canExtend(sub.status) && <Notice>该套餐已下架或暂不可用，目前无法续费或加购流量。</Notice>}
    {sub.status === 'exhausted' && !paused && !waitingForPanel(sub) && plan && <Notice warn>{sub.monthlyQuotaBytes
      ? '本期流量已用尽。有效期内可加购流量，续费不会提前重置。' : '流量已用尽。有效期内可加购流量或续费。'}</Notice>}
    <footer>
      <div className="actions">
        <small className="subtext">更新于 {dateTime(sub.updatedAt)}</small>
        <Link to="/tickets" hash={'subscription-' + sub.id} className="text-link">新建工单</Link>
      </div>
      <div className="actions">
        {!paused && sub.status === 'expired' && <Button asChild><Link to="/">重新选购</Link></Button>}
        {!paused && !sub.refundHold && canExtend(sub.status) && !waitingForPanel(sub) && plan && <>
          <Button variant="outline" onClick={() => show({view: 'confirm', intent: {kind: 'topup', subscription: sub, plan}})}><Plus size={15}/>加购流量</Button>
          <Button variant="outline" onClick={() => show({view: 'confirm', intent: {kind: 'renew', subscription: sub, plan}})}>续费</Button>
        </>}
        {!sub.refundHold && <SubscriptionLinks sub={sub}/>}
      </div>
    </footer>
  </article>
}

function Subscriptions({user}: {user: User}) {
  const subs = useSubscriptions(user)
  const {data: site} = useSite()
  const plans = usePlans()
  const hash = useRouterState({select: state => state.location.hash})
  const target = subs.data?.some(sub => 'subscription-' + sub.id === hash) ? hash : undefined
  useEffect(() => {
    if (target) document.getElementById(target)?.focus()
  }, [target])
  if (subs.error) return <Failure error={subs.error} retry={subs.refetch}/>
  if (subs.isPending) return <Loader/>
  if (!subs.data.length) return <NoRecord name="订阅"/>
  return <div className="subscription-list">
    <Notice>{subs.data.some(s => !s.xuiDelivery) && '模拟线路仅作演示，流量直连，不提供真实代理。'}订阅链接仅在生成时显示一次。</Notice>
    {site?.orderingPaused && <Notice warn>本站已暂停新购、续费和加购。已有订阅仍按原约定生效。</Notice>}
    {plans.error && <Failure error={plans.error} retry={plans.refetch}/>}
    {subs.data.map(sub => {
      const plan = plans.data?.find(p => p.id === sub.planId)
      return <UsageCard sub={sub} plan={plan} paused={!!site?.orderingPaused}
        unavailable={plans.isSuccess && !plan} key={user.id + '-' + sub.id}/>
    })}
  </div>
}

export function Account({page}: {page: AccountPage}) {
  const {data: user, error, isPending, refetch} = useSession()
  if (isPending) return <Loader/>
  if (error) return <Failure error={error} retry={refetch}/>
  const title = {
    subscriptions: '我的订阅', orders: '订单记录',
    notifications: '站内通知', security: '账户安全', tickets: '我的工单',
  }[page]
  return <div className="account-view">
    <header className="section-head">
      <h1>{title}</h1>
      {user && <button className="help-link" onClick={() => refresh()}><RefreshCw size={15}/>刷新</button>}
    </header>
    {!user ? <AccountWall/> : <>
      {page === 'orders' && <Orders user={user} actions={o =>
        <ViewAction onClick={() => show({view: 'order', id: o.id})}/>}/>}
      {page === 'subscriptions' && <Subscriptions user={user}/>}
      {page === 'notifications' && <Notifications user={user} key={user.id}/>}
      {page === 'security' && <Security user={user} key={user.id}/>}
      {page === 'tickets' && <Tickets user={user} key={user.id}/>}
    </>}
  </div>
}
