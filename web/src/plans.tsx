// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { animate } from 'motion/mini'
import {
  ArrowLeftRight, ArrowRight, ArrowUpRight, CalendarClock, ChevronDown, CirclePlus,
  Download, MonitorSmartphone, MousePointerClick, Repeat2, Route, ShoppingBag,
} from 'lucide-react'
import { usePlans, useSession, useSite, type Plan } from './api/client'
import { deliveryName, formatGB, money } from './domain'
import { channelName, hasLiveChannel } from './checkout'
import { planSummary, resetRule, type Months } from './billing'
import { PeriodPicker } from './period-picker'
import { show } from './overlay'
import { Button, Failure, Loader, Notice } from './ui'
import { Kite } from './kite'
import { PlanComparison } from './plan-comparison'

function Package({plan}: {plan: Plan}) {
  const session = useSession()
  const {data: site} = useSite()
  const paused = !!site?.orderingPaused
  const [choice, setChoice] = useState<Months>()
  const periods = plan.periods ?? []
  const period = periods.find(p => p.months === choice) ?? periods[0]
  const months = period?.months
  const amount = period?.priceMinor ?? plan.priceMinor
  const live = hasLiveChannel(site, amount)
  const channels = channelName(site, plan.currency, amount, plan.autoDelivery)
  const buy = () => {
    if (!session.data) show({view: 'auth', mode: 'login', plan, months})
    else show({view: 'confirm', intent: {kind: 'purchase', plan, months}})
  }
  const features = [
    {icon: <MousePointerClick/>, title: '手动选线', detail: plan.autoDelivery
      ? '交付完成后，在客户端手动选择套餐线路。' : '本地交付仅提供直连样例。'},
    {icon: <CirclePlus/>, title: '按需加量', detail: `${money(plan.topupMinor, plan.currency)} 增加 ${formatGB(plan.topupBytes)}，` +
      (period ? '仅当期有效，不延长订阅。' : '原有到期时间不变。')},
    period ? {icon: <Repeat2/>, title: '按月重置', detail: resetRule}
      : {icon: <Repeat2/>, title: '余量保留', detail: '到期前续费，剩余流量会与新额度合并。'},
  ]
  const price = money(amount, plan.currency).replace(/\.00$/, '')
  const lineNames = plan.lines.join(' · ')
  return <>
    <article className="plan-card">
      <div className="scenery"><Kite/></div>
      <section className="plan-overview" aria-label="套餐详情">
        <span className="plan-tag">{deliveryName(plan)}</span>
        <h2 className={plan.name.length > 9 ? 'long-name' : ''}>{plan.name}</h2>
        {period && <PeriodPicker periods={periods} value={period.months} choose={setChoice}/>}
        <div className={price.length > 6 ? 'price long-price' : 'price'} aria-live="polite">
          <strong>{price}</strong><span>/ {period ? months + ' 个月' : plan.days + ' 天'}</span>
        </div>
        <div className="specs">
          <div><Download/>{period ? '每月流量' : '共享流量'} <strong>{formatGB(plan.quotaBytes)}</strong></div>
          <div><Route/><span>套餐线路</span>
            {lineNames.length <= 18
              ? <strong>{lineNames}</strong>
              : <details><summary>共 {plan.lines.length} 条 <ChevronDown size={14}/></summary>
                <ol>{plan.lines.map(name => <li key={name}>{name}</li>)}</ol>
              </details>}
          </div>
          <div><ArrowLeftRight/>选线方式 <strong>手动切换</strong></div>
          <div><MonitorSmartphone/>适用客户端 <strong>Clash Verge</strong></div>
        </div>
        <Button size="lg" className="buy" onClick={buy} disabled={paused || session.isPending || session.isError}>
          {paused ? '暂停下单' : <>立即订阅 <ArrowRight size={19}/></>}
        </Button>
        <p className="price-caption">{channels && live ? `支持${channels}，正式支付会真实扣款` : channels
          ? `支持${channels}测试，不涉及真实扣款` : '暂未开放在线支付，提交订单不会自动开通'}</p>
      </section>
    </article>
    {session.error && <Failure error={session.error} retry={session.refetch}/>}
    <div className="perks">
      {features.map(f => <section key={f.title}>
        <div className="tile-icon">{f.icon}</div>
        <div><h3>{f.title}</h3><p>{f.detail}</p></div>
      </section>)}
    </div>
  </>
}

const faq = [
  ['购买后如何获取订阅链接？', '订单交付后，在「我的订阅」中找到对应套餐，点击「获取订阅链接」并验证登录密码。链接仅在签发时展示，请立即复制保存。'],
  ['如何停用旧的下载链接？', '在「我的订阅」中撤销链接并验证当前密码。撤销后，旧链接无法继续下载，已下载的副本仍会保留。需要新地址时可在订阅恢复可用后重新签发。'],
  ['流量如何计算？', '同一订阅的所有线路共享额度。固定天数套餐按整期计算流量。周期套餐' + resetRule + '3X-UI 订阅读取主控汇总用量。模拟用量由管理员录入，首次从零起算，之后按各线路累计读数的增量相加。若有一条线路计数回退，整批读数暂不计入，下一次仍与最后可信读数比较。1 GiB 等于 1,073,741,824 字节。'],
  ['套餐的交付方式有什么区别？', '3X-UI 自动交付在正式付款或管理员赠送后开通真实客户端。本地交付仅提供直连样例。真实测试交付需管理员单独确认，仅限测试使用。续费和加购沿用原订阅的交付方式。'],
  ['续费和加购流量有什么区别？', '续费从原到期时间顺延。固定天数套餐同时增加套餐流量，周期套餐沿用原月额度，不提前重置。加购只增加可用流量，周期套餐的加购流量在下次重置或订阅到期时失效。两者都保留原有线路、用量及订阅地址。'],
  ['套餐到期后还能使用吗？', '套餐到期后服务停止，需重新购买。有效期内用完流量可加购。周期套餐也可等到下一次流量重置。'],
]

function FAQ({all = false}: { all?: boolean }) {
  const {data: site} = useSite()
  const questions = all ? [...faq, ['下单后何时开通？', hasLiveChannel(site)
    ? '正式支付会真实扣款，到账后按订单约定交付。请在订单详情中核对交付方式和进度。'
    : channelName(site)
    ? '沙箱付款经服务端确认后，系统会安排本地模拟交付。返回后如仍待处理，可在「订单记录」打开详情查询支付结果。沙箱不涉及真实资金。'
    : '暂未开放在线支付。管理员赠送权益后，系统会逐条核对线路。可在「订单记录」查看交付进度，或在订单待处理时取消。']] : faq.slice(0, 3)
  return <section className="faq">
    <header className="flex items-center justify-between">
      <h2>常见问题</h2>
      {!all && <Link to="/guide" className="text-link">使用指南 <ArrowUpRight size={15}/></Link>}
    </header>
    <div className="surface faq-list">
      {questions.map(([question, answer]) =>
        <details key={question} onToggle={event => {
          const item = event.currentTarget
          const content = item.querySelector('p')
          if (item.open && content && !matchMedia('(prefers-reduced-motion: reduce)').matches) {
            animate(content, {opacity: [0, 1], transform: ['translateY(-3px)', 'translateY(0)']}, {duration: .18})
          }
        }}>
          <summary>{question}<ChevronDown size={18}/></summary>
          <p>{answer}</p>
        </details>)}
    </div>
  </section>
}

export function PlansPage() {
  const plans = usePlans()
  const {data: site} = useSite()
  const [choice, setChoice] = useState('')
  const selected = plans.data?.find(plan => plan.id === choice) ?? plans.data?.[0]
  return <>
    <h1 className="sr-only">选购套餐</h1>
    {plans.isPending ? <Loader/> : plans.error ? <Failure error={plans.error} retry={plans.refetch}/>
      : !selected ? <Notice>暂无可选套餐，请稍后再来。</Notice>
      : <>
        {plans.data.length > 1 && <PlanComparison plans={plans.data} current={selected} choose={setChoice}/>}
        {plans.data.length > 1 && <div className="plan-picker" role="group" aria-label="选择套餐">
          {plans.data.map(plan => <button key={plan.id} aria-pressed={plan.id === selected.id} onClick={() => setChoice(plan.id)}>
            <strong>{plan.name}</strong>
            <span>{planSummary(plan)}</span>
          </button>)}
        </div>}
        {site?.orderingPaused && <Notice warn>本站已暂停下单。待处理订单仍可在「订单记录」中取消。</Notice>}
        <Package key={selected.id} plan={selected}/>
      </>}
    <FAQ/>
  </>
}

export function GuidePage() {
  const {data: site} = useSite()
  const channels = channelName(site)
  const steps = [
    {icon: <ShoppingBag/>, label: '选购套餐', info: (site?.registrationEnabled ? '注册或登录' : '登录') + '后，核对套餐、期限与金额并提交订单。' +
      (channels ? `本站提供${channels}，以订单详情中的可用渠道为准。自动交付不支持沙箱付款。` : '暂未开放在线支付，提交订单不会自动开通。')},
    {icon: <CalendarClock/>, label: '等待交付', info: '在订单记录中查看进度。所有线路就绪后，前往「我的订阅」，使用登录密码获取一次性展示的订阅链接。'},
    {icon: <MonitorSmartphone/>, label: '导入与选线', info: '在 Clash Verge 的订阅页粘贴链接并导入，再手动选择线路。模拟线路均使用直连。3X-UI 订阅提供 Mihomo 和通用 Base64 链接，请勿转发。'},
  ]
  return <>
    <header className="section-head"><h1>使用指南</h1><Button asChild><Link to="/">选购套餐 <ArrowRight size={16}/></Link></Button></header>
    <section className="surface steps">
      {steps.map((s, i) => <div className="flex items-start gap-4" key={s.label}>
        <div className="tile-icon">{s.icon}</div>
        <div><h3>{i + 1}. {s.label}</h3><p className="subtext mt-1">{s.info}</p></div>
      </div>)}
      <Notice>重置链接会签发新地址，撤销链接只让旧地址失效。两种操作都保留订阅权益，也不会删除设备上已下载的配置。</Notice>
    </section>
    <FAQ all/>
  </>
}
