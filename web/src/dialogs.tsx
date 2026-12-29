// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ArrowRight, Check, CircleCheck, Clipboard, Eye, EyeOff, LockKeyhole } from 'lucide-react'
import { useForm } from 'react-hook-form'
import type { z } from 'zod'
import { operations, query, refresh, setSession, useOrder, useSite, type Order, type Plan, type Subscription, type User } from './api/client'
import { dateTime, formatGB, fullLink, kindText, money } from './domain'
import { credentials } from './credentials'
import { reviewSummary } from './review-text'
import { OrderTimeline } from './order-timeline'
import { hide, show, useOverlay, type PurchaseIntent } from './overlay'
import { Button, Details, Failure, LineStatus, Loader, Modal, Notice, Status } from './ui'

export function Dialogs({user}: {user?: User | null}) {
  const current = useOverlay(s => s.overlay)
  if (!current) return null
  if (current.view === 'auth') return <Auth key={current.mode} {...current}/>
  if (!user) return <Auth mode="login"/>
  switch (current.view) {
    case 'confirm': return <Confirm {...current.intent}/>
    case 'order': return <Checkout user={user} id={current.id}/>
    case 'download': return <Download sub={current.subscription}/>
    case 'review': return user.role === 'admin' ? <Review {...current}/> : null
  }
}

function Auth({mode, plan}: {mode: 'login' | 'register'; plan?: Plan}) {
  const [visible, setVisible] = useState(false)
  const {data: site} = useSite()
  const name = site?.siteName || 'SubKite'
  const signup = mode === 'register'
  const {register, handleSubmit, formState: {errors, isSubmitting}, setError} = useForm<z.infer<typeof credentials>>({
    resolver: zodResolver(credentials),
  })
  const submit = handleSubmit(async data => {
    try {
      const user = await operations[mode](data)
      await setSession(user)
      if (plan) show({view: 'confirm', intent: {kind: 'purchase', plan}})
      else hide()
    } catch (err) {
      setError('root', {message: err instanceof Error ? err.message : '操作未完成，请重试。'})
    }
  })
  if (signup && !site?.registrationEnabled) return <Modal close={hide} title="注册已关闭" description="已有账号可以继续登录。">
    <Button onClick={() => show({view: 'auth', mode: 'login', plan})}>去登录</Button>
  </Modal>
  return <Modal close={hide} busy={isSubmitting} title={signup ? `创建 ${name} 账号` : `登录 ${name}`}
    description={plan ? `${signup ? '注册' : '登录'}后继续确认「${plan.name}」订单。` : '使用邮箱管理你的订阅和订单。'}>
    <form onSubmit={submit} className="form-grid" noValidate>
      <label className="field">邮箱地址
        <input {...register('email')} type="email" autoComplete="email" placeholder="you@example.com" aria-invalid={!!errors.email} />
        {errors.email && <small role="alert">{errors.email.message}</small>}
      </label>
      <label className="field">密码
        <span className="relative flex items-center">
          <input {...register('password')} type={visible ? 'text' : 'password'} autoComplete={signup ? 'new-password' : 'current-password'}
            placeholder={signup ? '至少 8 个字符' : '请输入密码'} aria-invalid={!!errors.password} style={{paddingRight: 45}} />
          <button className="input-icon" type="button" aria-label={visible ? '隐藏密码' : '显示密码'} onClick={() => setVisible(!visible)}>
            {visible ? <EyeOff size={18}/> : <Eye size={18}/>}
          </button>
        </span>
        {errors.password && <small role="alert">{errors.password.message}</small>}
      </label>
      {errors.root && <Notice warn>{errors.root.message}</Notice>}
      <Button type="submit" size="lg" loading={isSubmitting}>{signup ? '注册并登录' : '登录'}</Button>
      {site?.registrationEnabled && <div className="subtext text-center">
        {signup ? '已有账号？' : '还没有账号？'}
        <button type="button" className="text-link" disabled={isSubmitting}
          onClick={() => show({view: 'auth', mode: signup ? 'login' : 'register', plan})}>{signup ? '去登录' : '立即注册'}</button>
      </div>}
    </form>
  </Modal>
}

function Confirm({kind, subscription, plan}: PurchaseIntent) {
  const [requestId] = useState(() => crypto.randomUUID())
  const {data: site} = useSite()
  const topup = kind === 'topup'
  const buy = useMutation({
    mutationFn: () => operations.buy({kind, requestId, planId: plan.id, planRevision: plan.revision, subscriptionId: subscription?.id}),
    onError: () => query.invalidateQueries({queryKey: ['plans']}),
    onSuccess(order) {
      void refresh()
      show({view: 'order', id: order.id})
    },
  })
  if (site?.orderingPaused && !buy.isPending) return <Modal title="暂停下单" close={hide}
    description="本站已暂停新购、续费和加购。已有订单仍可在订单记录中处理。">
    <Button className="w-full" onClick={hide}>知道了</Button>
  </Modal>
  return <Modal title="确认订单" description="请核对套餐和费用，提交订单后可模拟付款。" busy={buy.isPending} close={hide}>
    <Details rows={[
      ['购买项目', `${plan.name} · ${kindText[kind]}`],
      ...(subscription ? [['目标订阅', subscription.id] as [string, string]] : []),
      ['线路', subscription ? subscription.lines?.map(line => line.name).join('、') || '保留原线路' : plan.lines.join('、')],
      ['有效期', topup ? '保持不变' : `${subscription ? '延长 ' : ''}${plan.days} 天`],
      ['共享流量', `${subscription ? '增加 ' : ''}${formatGB(topup ? plan.topupBytes : plan.quotaBytes)}`],
      ['应付金额', <b className="amount" key="price">{money(topup ? plan.topupMinor : plan.priceMinor, plan.currency)}</b>],
    ]}/>
    {subscription && <Notice>原有线路、已用流量及订阅地址保持不变。{topup ? '加购流量不延长有效期。' : '续费从原到期时间起算。'}</Notice>}
    {buy.error && <Failure error={buy.error}/>}
    <Button className="w-full mt-5" size="lg" loading={buy.isPending} onClick={() => buy.mutate()}>提交订单 <ArrowRight size={17}/></Button>
  </Modal>
}

const paymentHelp: Record<string, string> = {
  pending: '测试环境仅模拟付款，不会实际扣款。',
  paid: '已收到模拟付款，正在安排交付。请勿重复付款。',
  processing: '正在核对订单中的线路，可以关闭窗口，稍后在订单记录中查看。',
  partial: '线路尚未全部就绪，系统已安排重试。请勿重复付款。',
  review: '异常款项未入账，正在等待管理员核对。请勿重复付款。',
  returned: '异常款项已全部模拟退回。本单未入账、未交付，不涉及真实退款。',
  delivered: '已完成模拟交付，可以在我的订阅中查看。',
  failed: '交付未完成，请保留订单号并联系管理员处理。',
  cancelled: '订单已取消。如有需要，可重新选购套餐。',
  expired: '订单已超时，请重新选购套餐。',
}

function Checkout({user, id}: {user: User; id: string}) {
  const {data: order, error, refetch} = useOrder(user, id)
  const action = useMutation({
    mutationFn: (method: 'pay' | 'cancel') => operations[method](id),
    onSuccess(order) {
      query.setQueryData(['order', user.id, id], order)
      void refresh()
    },
    onError: () => { void refetch() },
  })
  return <Modal title={order?.status === 'pending' ? '订单支付' : '订单详情'}
    description="下单、支付与交付记录" close={hide} busy={action.isPending}>
    {error ? <Failure error={error} retry={refetch}/> : !order ? <Loader/> : <>
      <Details rows={[
        ['订单状态', <Status key="status" value={order.status}/>], ['订单号', order.id],
        ['项目', `${order.planName} · ${kindText[order.kind]}`], ['下单时间', dateTime(order.createdAt)],
        ...(order.status === 'pending' ? [['支付截止', dateTime(order.payBefore)] as [string, string]] : []),
        ['订单金额', <b className="amount" key="amount">{money(order.amountMinor, order.currency)}</b>],
        ...(reviewSummary(order) ? [['异常款项', reviewSummary(order)] as [string, string]] : []),
      ]}/>
      {order.lines?.length > 0 && <LineStatus lines={order.lines}/>}
      <Notice warn={['review', 'failed'].includes(order.status)}>{paymentHelp[order.status] || '请稍后刷新订单。'}</Notice>
      {reviewSummary(order) && !['review', 'returned'].includes(order.status) &&
        <Notice warn={order.reviewPending > 0}>另有未入账的异常款项。核对和模拟退回不影响原订单权益，不涉及真实退款。</Notice>}
      {!action.isPending && <Link to="/tickets" hash={'order-' + order.id} className="text-link mt-3" onClick={hide}>
        就此订单新建工单 <ArrowRight size={14}/>
      </Link>}
      {action.error && <Failure error={action.error}/>}
      <div className="actions mt-5">
        {order.status === 'pending' ? <>
          <Button disabled={action.isPending} onClick={() => action.mutate('cancel')} variant="outline">取消订单</Button>
          <Button className="flex-1" size="lg" onClick={() => action.mutate('pay')} loading={action.isPending}>模拟支付</Button>
        </> : order.status === 'delivered' ?
          <Button asChild size="lg" className="w-full"><Link to="/subscriptions" onClick={() => { void refresh(); hide() }}>
            查看我的订阅 <ArrowRight size={17}/>
          </Link></Button> :
          <Button className="w-full" variant="outline" onClick={hide}>返回</Button>}
      </div>
      <OrderTimeline user={user} order={order}/>
    </>}
  </Modal>
}

function Download({sub}: {sub: Subscription}) {
  const [copied, setCopied] = useState(false)
  const [copyFailed, setCopyFailed] = useState(false)
  const [password, setPassword] = useState('')
  const action = useMutation({
    mutationFn: async () => fullLink((await operations.link(sub.id, password)).url, window.location.origin),
    onSuccess() {
      setPassword('')
      void refresh()
    },
  })
  const text = sub.hasLink ? '重置订阅链接' : '获取订阅链接'
  async function copy(url: string) {
    try {
      await navigator.clipboard.writeText(url)
      setCopied(true)
      setCopyFailed(false)
    } catch { setCopyFailed(true) }
  }
  return <Modal title={action.data ? '订阅链接已生成' : text} close={hide} busy={action.isPending}
    description={`${sub.planName} · ${sub.id}`}>
    {action.data ? <>
      <Notice>链接只在本次显示，请立即复制并妥善保管。所有线路均为模拟选项，实际流量直连，不提供真实代理。</Notice>
      <input className="mono mt-4" readOnly aria-label="订阅链接" value={action.data} onFocus={e => e.currentTarget.select()}/>
      {copyFailed && <Notice warn>无法访问剪贴板，请选中链接后手动复制。</Notice>}
      <Button className="w-full mt-4" size="lg" onClick={() => copy(action.data)}>
        {copied ? <><Check size={17}/> 已复制</> : <><Clipboard size={17}/> 复制链接</>}
      </Button>
    </> : <form className="form-grid" onSubmit={e => { e.preventDefault(); action.mutate() }}>
      <Notice warn={sub.hasLink}>{sub.hasLink ? '旧地址将立即失效，所有设备都需更新订阅链接。重置不会撤销已经下载的连接配置。' : '链接只在生成后显示一次，请妥善保管。'}</Notice>
      <label className="field">验证登录密码
        <input type="password" autoComplete="current-password" value={password} onChange={e => setPassword(e.target.value)} required placeholder="请输入账号密码"/>
      </label>
      {action.error && <Failure error={action.error}/>}
      <Button type="submit" size="lg" loading={action.isPending}><LockKeyhole size={16}/>{text}</Button>
    </form>}
  </Modal>
}

function Review({action, record}: {action: 'retry' | 'pause' | 'resume'; record: Subscription | Order}) {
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
