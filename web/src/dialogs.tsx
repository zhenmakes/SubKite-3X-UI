// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useEffect, useRef, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useWatch } from 'react-hook-form'
import { Link } from '@tanstack/react-router'
import { ArrowRight, ArrowUpRight, CreditCard, Wallet } from 'lucide-react'
import { CredentialFields } from './sign-in'
import { EmailCode, PasswordRecovery } from './email-code'
import { useCredentials } from './credentials'
import { allowedRole } from './entry'
import { operations, PaymentCheckWait, query, refresh, setSession, useOrder, useSite, type Order, type Plan, type User } from './api/customer'
import { dateTime, deliveryName, formatGB, kindText, money, orderSource } from './domain'
import { orderTerms, resetRule, type Months } from './billing'
import { PeriodPicker } from './period-picker'
import { checkoutActions, channelName, hasLiveChannel, checkoutDestination, paymentAttempts,
  type CheckoutMethod, type Gateway, type ScanPayment } from './checkout'
import { PaymentOptions, ScanCheckout } from './alipay-checkout'
import { reviewSummary } from './review-text'
import { OrderTimeline } from './order-timeline'
import { OrderService, ServiceLink } from './order-service'
import { blocksDelivery, refundHelp } from './after-sales'
import { hide, show, useOverlay, type PurchaseIntent } from './overlay'
import { Button, Details, Failure, LineStatus, Loader, Modal, Notice, Status } from './ui'

export function Dialogs({user}: {user?: User | null}) {
  const current = useOverlay(s => s.overlay)
  if (!current) return null
  if (current.view === 'auth') return <Auth key={current.mode} {...current}/>
  if (!user) return <Auth mode="login" resumeOrder={current.view === 'order' && !!current.gateway}/>
  switch (current.view) {
    case 'confirm': return <Confirm {...current.intent}/>
    case 'order': return <Checkout key={user.id + ':' + current.id} user={user} id={current.id} gateway={current.gateway}/>
  }
}

function Auth({mode, plan, months, resumeOrder}: {mode: 'login' | 'register'; plan?: Plan; months?: Months; resumeOrder?: boolean}) {
  const {data: site} = useSite()
  const name = site?.siteName || 'SubKite'
  const signup = mode === 'register'
  const verify = signup && !!site?.verifyRegistration
  const form = useCredentials(verify)
  const {handleSubmit, formState: {isSubmitting, errors}, setError, register} = form
  const email = useWatch({control: form.control, name: 'email', defaultValue: ''})
  const [recovering, setRecovering] = useState(false)
  const [recovered, setRecovered] = useState(false)
  const submit = handleSubmit(async data => {
    setRecovered(false)
    try {
      const user = await operations[mode]({email: data.email, password: data.password, ...(verify && {code: data.code})})
      if (!allowedRole(user.role)) throw new Error('请使用普通用户或客服账号登录订阅中心。')
      await setSession(user)
      if (plan) show({view: 'confirm', intent: {kind: 'purchase', plan, months}})
      else if (!resumeOrder) hide()
    } catch (err) {
      setError('root', {message: err instanceof Error ? err.message : '操作未完成，请重试。'})
    }
  })
  if (recovering) return <PasswordRecovery email={email} enabled={!!site?.passwordRecovery} back={address => {
    form.reset({email: address || email, password: ''})
    setRecovered(!!address)
    setRecovering(false)
  }}/>
  if (signup && !site?.registrationEnabled) return <Modal close={hide} title="注册已关闭" description="已有账号可以继续登录。">
    <Button onClick={() => show({view: 'auth', mode: 'login', plan, months})}>去登录</Button>
  </Modal>
  return <Modal close={hide} busy={isSubmitting} title={signup ? `创建 ${name} 账号` : `登录 ${name}`}
    description={plan ? `${signup ? '注册' : '登录'}后继续确认「${plan.name}」订单。` : '使用邮箱管理你的订阅和订单。'}>
    <form onSubmit={submit} className="form-grid" noValidate>
      {recovered && <Notice>密码已重置，请使用新密码登录。</Notice>}
      <CredentialFields form={form} signup={signup}>
        {verify && <EmailCode purpose="register" email={email} input={register('code')} error={errors.code?.message}
          disabled={isSubmitting} validateEmail={() => form.trigger('email', {shouldFocus: true})}
          onSent={() => {form.clearErrors('root'); form.resetField('code', {defaultValue: ''})}}/>}
      </CredentialFields>
      {!signup && site?.passwordRecovery && <button type="button" className="text-link justify-self-end -mt-2"
        disabled={isSubmitting} onClick={() => {form.reset({email, password: ''}); setRecovering(true)}}>忘记密码？</button>}
      <Button type="submit" size="lg" loading={isSubmitting}>{signup ? '注册并登录' : '登录'}</Button>
      {site?.registrationEnabled && <div className="subtext text-center">
        {signup ? '已有账号？' : '还没有账号？'}
        <button type="button" className="text-link" disabled={isSubmitting}
          onClick={() => show({view: 'auth', mode: signup ? 'login' : 'register', plan, months})}>{signup ? '去登录' : '立即注册'}</button>
      </div>}
    </form>
  </Modal>
}

function Confirm({kind, subscription, plan, months}: PurchaseIntent) {
  const {data: site} = useSite()
  const topup = kind === 'topup'
  const periods = topup ? [] : plan.periods ?? []
  const [choice, setChoice] = useState(months)
  const period = periods.find(p => p.months === choice) ?? periods[0]
  // Retry a lost response with the same key, but never reuse a key across different prices.
  const [ids] = useState(() => (periods.length ? periods : [undefined]).map(() => crypto.randomUUID()))
  const requestId = ids[period ? periods.indexOf(period) : 0]
  const amount = topup ? plan.topupMinor : period?.priceMinor ?? plan.priceMinor
  const quota = topup ? plan.topupBytes : subscription?.monthlyQuotaBytes ?? plan.quotaBytes
  const duration = period ? period.months + ' 个月' : plan.days + ' 天'
  // Renewals and top-ups inherit the subscription snapshot, even after a plan edit.
  const delivery = subscription ?? plan
  const channels = (!subscription?.xuiDelivery || delivery.autoDelivery) &&
    channelName(site, plan.currency, amount, delivery.autoDelivery)
  const buy = useMutation({
    mutationFn: () => operations.buy({kind, requestId, planId: plan.id, planRevision: plan.revision,
      subscriptionId: subscription?.id, months: period?.months}),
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
  return <Modal title="确认订单" description={delivery.autoDelivery && channels
    ? '提交订单不会扣款。正式支付成功后将自动同步到 3X-UI 主控，不支持沙箱付款。'
    : channels && hasLiveChannel(site, amount)
    ? '提交订单不会扣款。订单详情中标为正式支付的渠道会真实扣款，仅提供本地样例交付。'
    : channels ? `提交后可使用${channels}测试支付。仅用于本地模拟交付，不涉及真实扣款。`
    : '暂未开放在线支付。提交订单不会扣款，也不会自动开通权益。'}
    busy={buy.isPending} close={hide}>
    {period && <PeriodPicker periods={periods} value={period.months} disabled={buy.isPending}
      choose={next => {buy.reset(); setChoice(next)}}/>}
    <Details rows={[
      ['购买项目', `${plan.name} · ${kindText[kind]}`],
      ['交付方式', deliveryName(delivery)],
      ...(subscription ? [['目标订阅', subscription.id] as [string, string]] : []),
      ['线路', subscription ? subscription.lines?.map(line => line.name).join('、') || '保留原线路' : plan.lines.join('、')],
      ['有效期', topup ? '保持不变' : (subscription ? '延长 ' : '') + duration],
      [period ? '每月流量' : '共享流量', (subscription && !period ? '增加 ' : '') + formatGB(quota)],
      ['订单原价', <b className="amount" key="price" aria-live="polite">{money(amount, plan.currency)}</b>],
    ]}/>
    {period && !subscription && <Notice>{resetRule}加购仅当期有效。</Notice>}
    {subscription && <Notice>原有线路、已用流量及订阅地址保持不变。{topup
      ? subscription.monthlyQuotaBytes ? '加购流量仅当期有效，下次重置或订阅到期时失效。' : '加购流量不延长有效期。'
      : period ? '续费只延长有效期，沿用原月额度，不提前重置流量。' : '续费从原到期时间起算。'}
      {subscription.monthlyQuotaBytes && topup && '本期截止 ' + dateTime(subscription.nextResetAt || subscription.expiresAt) + '。'}
    </Notice>}
    {buy.error && <Failure error={buy.error}/>}
    <Button className="w-full mt-5" size="lg" loading={buy.isPending} onClick={() => buy.mutate()}>提交订单 <ArrowRight size={17}/></Button>
  </Modal>
}

const orderHelp: Record<string, string> = {
  pending: '暂未开放在线支付。可在截止前取消订单，逾期未处理的订单将自动失效。',
  paid: '订单已入账，正在安排交付。请勿重复付款。',
  processing: '正在核对订单中的线路，可以关闭窗口，稍后在订单记录中查看。',
  partial: '线路尚未全部就绪，系统已安排重试。',
  review: '异常款项未入账，正在等待管理员核对。请勿重复付款。',
  returned: '异常款项已全部登记退回。本单未入账、未交付。',
  delivered: '已完成模拟交付，可以在我的订阅中查看。',
  failed: '交付未完成，请保留订单号并联系管理员处理。',
  cancelled: '订单已取消。如有需要，可重新选购套餐。',
  expired: '订单已超时，请重新选购套餐。',
}

const testHelp: Record<string, string> = {
  pending: '暂未开放在线支付。此订阅仅支持在原测试主控交付，可在截止前取消订单。',
  delivered: '测试交付已完成。可在「我的订阅」中获取真实客户端配置，仅限测试使用。',
}

const autoHelp: Record<string, string> = {
  pending: '暂未开放在线支付，当前仅支持管理员赠送。可在截止前取消订单。',
  delivered: '3X-UI 自动交付已完成。可在「我的订阅」中查看额度并获取订阅链接。',
}

function Checkout({user, id, gateway}: {user: User; id: string; gateway?: Gateway}) {
  const {data: site} = useSite()
  const {data: order, error, refetch, dataUpdatedAt} = useOrder(user, id)
  const {checkout, stripe, epusdt, check, closing, stripeClosing} = checkoutActions(order, site, dataUpdatedAt)
  const returning = gateway && order?.[`${gateway}Attempt`]
  const [scan, setScan] = useState<ScanPayment | 'expired'>()
  const scanning = !!scan && scan !== 'expired'
  const [confirm, setConfirm] = useState<CheckoutMethod>()
  const [service, setService] = useState(false)
  const liveAlipay = !!checkout && !!site?.alipayLive
  const liveStripe = !!stripe && !!site?.stripeLive
  const realPayment = liveAlipay || liveStripe || !!epusdt
  const isLive = (method: CheckoutMethod) => method === 'epusdt' ? !!epusdt : method === 'stripe' ? liveStripe : liveAlipay
  const request = useRef<AbortController | null>(null)
  // Discard in-flight lookups when the QR view ends, including settlement
  // detected by the independent order refresh or a change of account.
  useEffect(() => () => request.current?.abort(), [scanning])
  const current = () => query.getQueryData<User>(['me'])?.id === user.id
  const orderKey = ['order', user.id, id]
  const action = useMutation({
    networkMode: 'always',
    async mutationFn(input: 'cancel' | CheckoutMethod | 'checkPayment' | {live: CheckoutMethod}) {
      if (!current()) return
      const live = typeof input === 'object'
      const operation = live ? input.live : input
      if (operation === 'cancel') return operations.cancel(id)
      const controller = new AbortController()
      request.current = controller
      const {signal} = controller
      if (operation === 'checkPayment') {
        const updated = await operations.checkPayment(id, signal).catch(reason => {
          if (!signal.aborted) throw reason
        })
        return signal.aborted ? undefined : updated
      }
      // Consume the redirect or QR here so neither enters the mutation cache.
      const result = await operations.checkout(id, operation, signal, live)
      const latest = query.getQueryData<Order>(orderKey)
      const channel = operation === 'stripe' || operation === 'epusdt' ? operation : 'alipay'
      if (signal.aborted || !current() || !latest || latest.status !== 'pending' || latest.reviewPending ||
        latest.reviewReturned || paymentAttempts(latest).some(attempt => attempt !== channel)) return
      const target = checkoutDestination(operation, result, latest.payBefore, Date.now(), live, site?.epusdtOrigin)
      if (typeof target === 'string') {
        try { window.location.assign(target) }
        catch { throw new Error('未能打开收银台，请重新尝试。') }
      } else {
        setScan(target)
        void refetch()
      }
    },
    onSuccess(order) {
      if (!order || !current() || order.id !== id) return
      query.setQueryData(orderKey, order)
      void refresh()
    },
    onError: (reason, operation) => {
      if (!current() || reason instanceof PaymentCheckWait || (operation !== 'cancel' && request.current?.signal.aborted)) return
      if (operation !== 'checkPayment' && operation !== 'cancel') void query.invalidateQueries({queryKey: ['site']})
      void refetch()
    },
  })
  const checked = useRef(false)
  const {mutate, isPending} = action
  const variables = typeof action.variables === 'object' ? action.variables.live : action.variables
  function selectPayment(method: CheckoutMethod) {
    setScan(undefined)
    if (isLive(method)) setConfirm(method)
    else mutate(method)
  }
  useEffect(() => {
    if (returning && check && !checked.current) {
      checked.current = true
      mutate('checkPayment')
    }
  }, [returning, check, mutate])
  if (scan && (error || order?.status !== 'pending' || order.stripeAttempt || order.epusdtAttempt || !(check || checkout || closing))) setScan(undefined)
  if (confirm && (error || !isLive(confirm))) setConfirm(undefined)
  if (service && order) return <OrderService user={user} order={order} close={() => setService(false)}/>
  if (confirm && order && !error && isLive(confirm)) {
    const back = () => setConfirm(undefined)
    return <Modal title="确认正式支付" close={back} description={order.autoDelivery
      ? '完成付款会真实扣款。入账后将按订单自动开通或更新 3X-UI 订阅。'
      : '完成付款会真实扣款。当前订单仅交付本地直连样例，不会开通真实线路。'}>
      <Details rows={[
        ['支付渠道', confirm === 'epusdt' ? 'EPUSDT · USDT (TRC20)' : confirm === 'stripe' ? 'Stripe' : '支付宝'],
        ['套餐', order.planName],
        ...orderTerms(order),
        [confirm === 'epusdt' ? '订单金额' : '应付金额', money(order.amountMinor, order.currency)],
      ]}/>
      {confirm === 'epusdt' && <Notice warn>仅支持 TRC20 网络。请按收银台显示的 USDT 金额和地址转账，链上转账无法撤销。</Notice>}
      <div className="actions mt-5">
        <Button variant="outline" onClick={back}>返回订单</Button>
        <Button onClick={() => { back(); mutate({live: confirm}) }}>继续正式支付</Button>
      </div>
    </Modal>
  }
  if (scanning && order) return <Modal title={scan.live ? '支付宝正式扫码支付' : '支付宝沙箱扫码支付'}
    description={scan.live ? '请使用支付宝扫码。确认付款会真实扣款。' : '请使用支付宝沙箱客户端扫一扫，不涉及真实扣款。'} close={hide}>
    <ScanCheckout order={order} payment={scan} checking={isPending} error={action.error}
      check={() => mutate('checkPayment')} close={expired => {
        request.current?.abort()
        action.reset()
        setScan(expired ? 'expired' : undefined)
      }}/>
  </Modal>
  const pendingHelp = check && order?.epusdtAttempt && order.status === 'pending' ? '正在等待 EPUSDT 通知。若已转账，请勿重复付款。'
    : check && order?.status === 'pending' ? '若已付款，请先查询支付结果，避免重复支付。'
    : realPayment && order?.autoDelivery ? '正式支付会真实扣款。入账后系统将自动交付，请核对支付渠道和金额。'
    : realPayment ? '正式支付会真实扣款，仅交付本地直连样例。请核对支付渠道和金额。'
    : order?.status === 'pending' && order.targetLive !== undefined && !checkout && !stripe && !closing && !stripeClosing
      ? '续费或加量须沿用原订阅的支付环境，目前没有可用的同环境渠道。'
    : stripe && checkout ? '请选择一个沙箱渠道。发起支付后，本单只能使用原渠道，不涉及真实扣款。'
    : stripe ? '将跳转至 Stripe 托管收银台，请使用测试付款方式，不涉及真实扣款。'
    : checkout ? '请使用支付宝沙箱买家账号完成测试。沙箱不涉及真实扣款。'
    : closing ? '距离截止不足 1 分钟，无法发起新的支付。'
    : stripeClosing ? '剩余时间不足 31 分钟，无法首次发起 Stripe 支付。' : ''
  return <Modal title="订单详情" description="查看订单信息与交付进度" close={hide} busy={action.isPending}>
    {error ? <Failure error={error} retry={refetch}/> : !order ? <Loader/> : <>
      <Details rows={[
        ['订单状态', <Status key="status" value={order.status}/>], ['订单号', order.id],
        ['项目', `${order.planName} · ${kindText[order.kind]}`], ['下单时间', dateTime(order.createdAt)],
        ...orderTerms(order),
        ['交付方式', deliveryName(order)],
        ...(order.status === 'pending' ? [['处理截止', dateTime(order.payBefore)] as [string, string]] : []),
        ...(orderSource(order) ? [['订单类型', orderSource(order)] as [string, string]] : []),
        ['订单原价', <b className="amount" key="amount">{money(order.amountMinor, order.currency)}</b>],
        ...(reviewSummary(order) ? [['异常款项', reviewSummary(order)] as [string, string]] : []),
      ]}/>
      {order.lines?.length > 0 && <LineStatus lines={order.lines}/>}
      <Notice warn={realPayment || !!order.epusdtAttempt || ['review', 'failed'].includes(order.status)}>
        {order.legacyPayment && '此历史记录不涉及真实资金。'}
        {(order.alipayAttempt || order.stripeAttempt || order.epusdtAttempt) &&
          (order.paymentLive || order.epusdtAttempt ? '本单使用正式支付。' : '此沙箱订单不涉及真实资金。')}
        {refundHelp(order.refundState) || pendingHelp || (order.autoDelivery ? autoHelp[order.status] : order.xuiDelivery && testHelp[order.status]) ||
          orderHelp[order.status] || '请稍后刷新订单。'}
        {(checkout || epusdt) && stripeClosing && '首次使用 Stripe 至少需剩余 31 分钟。'}
        {check && '两次查单请间隔至少 5 秒。'}
      </Notice>
      {reviewSummary(order) && !['review', 'returned'].includes(order.status) &&
        <Notice warn={order.reviewPending > 0}>另有未入账的异常款项。核对和退回登记不影响原订单权益。</Notice>}
      {!action.isPending && <Link to="/tickets" hash={'order-' + order.id} className="text-link mt-3" onClick={hide}>
        就此订单新建工单 <ArrowRight size={14}/>
      </Link>}
      {scan === 'expired' && <Notice>二维码已过期。若已付款，请先查询支付结果。</Notice>}
      {action.error && (order.status === 'pending' || check) && (action.error instanceof PaymentCheckWait
        ? <Notice>{action.error.message}</Notice> : <Failure error={action.error}/>)}
      {checkout && <PaymentOptions live={liveAlipay} pending={isPending ? variables : undefined} select={selectPayment}/>}
      {stripe && <Button variant="outline" className="w-full mt-4" size="lg" disabled={isPending}
        loading={isPending && variables === 'stripe'} onClick={() => selectPayment('stripe')}>
        <CreditCard size={18} aria-hidden/>{liveStripe ? 'Stripe 正式支付' : 'Stripe 测试支付'} <ArrowUpRight size={16} aria-hidden/>
      </Button>}
      {epusdt && <Button variant="outline" className="w-full mt-4" size="lg" disabled={isPending}
        loading={isPending && variables === 'epusdt'} onClick={() => selectPayment('epusdt')}>
        <Wallet size={18} aria-hidden/>EPUSDT · USDT (TRC20) <ArrowUpRight size={16} aria-hidden/>
      </Button>}
      <div className="actions mt-5">
        {order.status === 'pending' ? <>
          <Button disabled={isPending} loading={isPending && variables === 'cancel'}
            onClick={() => mutate('cancel')} variant="outline">取消订单</Button>
          {!check && <Button className="flex-1" variant={checkout || stripe || epusdt ? 'outline' : 'primary'} onClick={hide} disabled={isPending}>返回</Button>}
        </> : order.status === 'delivered' && !blocksDelivery(order.refundState) ?
          <Button asChild size="lg" className="w-full"><Link to="/subscriptions" onClick={() => { void refresh(); hide() }}>
            查看我的订阅 <ArrowRight size={17}/>
          </Link></Button> :
          !check && <Button className="w-full" variant="outline" onClick={hide}>返回</Button>}
        {check && <Button className="flex-1" variant="outline" disabled={isPending} loading={isPending && variables === 'checkPayment'}
          onClick={() => mutate('checkPayment')}>{isPending && variables === 'checkPayment' ? '正在查单'
            : order.epusdtAttempt ? '刷新支付状态' : '查询支付结果'}</Button>}
      </div>
      <ServiceLink order={order} open={() => setService(true)}/>
      <OrderTimeline user={user} order={order}/>
    </>}
  </Modal>
}
