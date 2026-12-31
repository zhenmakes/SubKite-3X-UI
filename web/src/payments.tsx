// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Check, CreditCard, KeyRound, RefreshCw } from 'lucide-react'
import { operations, query, SettingsConflict, useAlipaySettings, type Model, type User } from './api/admin'
import { alipayDefaults, alipayInput, type AlipayForm } from './alipay-input'
import { StripeSettings } from './stripe-settings'
import { Button, Failure, Loader, Notice } from './ui'
import './settings.css'

type Saved = Model['AlipaySettings']

export function Payments({user}: {user: User}) {
  const [stripe, setStripe] = useState(false)
  return <>
    <div className="inbox-switch w-fit mb-4 text-sm" role="group" aria-label="选择支付渠道">
      <button type="button" aria-pressed={!stripe} onClick={() => setStripe(false)}>支付宝沙箱</button>
      <button type="button" aria-pressed={stripe} onClick={() => setStripe(true)}>Stripe 沙箱</button>
    </div>
    {stripe ? <StripeSettings key={user.id} user={user}/> : <AlipaySettings key={user.id} user={user}/>}
  </>
}

function AlipaySettings({user}: {user: User}) {
  const {data, error, refetch, isFetching} = useAlipaySettings(user)
  if (!data) return error ? <Failure error={error} retry={refetch}/> : <Loader/>
  return <>
    {error && <Failure error={error} retry={refetch}/>}
    <AlipayEditor user={user} current={data} loading={isFetching} reload={async () => (await refetch()).data}/>
  </>
}

function AlipayEditor({user, current, loading, reload}: {
  user: User; current: Saved; loading: boolean; reload: () => Promise<Saved | undefined>
}) {
  const [saved, setSaved] = useState(current)
  const [success, setSuccess] = useState(false)
  const [conflict, setConflict] = useState(false)
  const {register, reset, setError, handleSubmit, formState: {errors, dirtyFields, isSubmitting}} =
    useForm<AlipayForm, unknown, Model['UpdateAlipaySettings']>({
      resolver: zodResolver(alipayInput(saved)),
      defaultValues: alipayDefaults(saved),
    })
  const stale = conflict || current.revision !== saved.revision
  const changed = Object.keys(dirtyFields).some(key => key !== 'reason')
  const restore = (next: Saved) => {
    setSaved(next)
    reset(alipayDefaults(next))
    setConflict(false)
    setSuccess(false)
  }
  const submit = handleSubmit(async body => {
    if (stale || !changed) return
    try {
      // Keep keys out of the query and mutation caches.
      const next = await operations.updateAlipay(body)
      const key = ['admin', user.id, 'alipay']
      await query.cancelQueries({queryKey: key})
      if (query.getQueryData<User>(['me'])?.id !== user.id) return
      query.setQueryData(key, next)
      void query.invalidateQueries({queryKey: ['admin', user.id, 'audit']})
      void query.invalidateQueries({queryKey: ['site']})
      restore(next)
      setSuccess(true)
    } catch (e) {
      if (e instanceof SettingsConflict) setConflict(true)
      else setError('root', {message: e instanceof Error ? e.message : '未能保存支付渠道，请重试。'})
    }
  })

  return <form aria-label="支付宝沙箱配置" className="settings" onSubmit={submit} noValidate autoComplete="off"
    aria-busy={isSubmitting} onChange={() => setSuccess(false)}>
    <Notice warn>电脑网站支付、手机网站支付和扫码支付均仅用于支付宝沙箱测试，不涉及真实资金。请勿上传生产密钥。</Notice>
    <fieldset disabled={isSubmitting} className="settings-grid">
      <section className="surface">
        <header><CreditCard size={17} aria-hidden/><h2>支付宝沙箱</h2>
          <label className="settings-switch">启用渠道
            <input role="switch" type="checkbox" {...register('enabled')} aria-describedby="alipay-help"/>
          </label>
        </header>
        <div className="settings-body">
          <p id="alipay-help">仅支持人民币订单和本地模拟交付。停用后不再发起新支付，已有交易仍可接收通知和查单。</p>
          {([['appId', 'APP ID'], ['sellerId', '卖家 UID']] as const).map(([field, label]) =>
            <div key={field} className="field">
              <label htmlFor={field}>{label}</label>
              <input id={field} {...register(field)} inputMode="numeric" placeholder="填写沙箱中的数字编号"
                aria-invalid={!!errors[field]}/>
              {errors[field] && <small role="alert">{errors[field].message}</small>}
            </div>)}
        </div>
      </section>
      <section className="surface">
        <header><KeyRound size={17} aria-hidden/><h2>签名与验签</h2>
          <span className={'status ml-auto ' + (saved.hasKeys ? 'ok' : 'off')}>{saved.hasKeys ? '已配置密钥' : '未配置密钥'}</span>
        </header>
        <div className="settings-body">
          <p>使用 RSA2，支持 PEM 或 Base64 格式，密钥长度至少 2048 位。请使用支付宝提供的公钥，勿填应用公钥。</p>
          {([['privateKey', '应用私钥'], ['alipayPublicKey', '支付宝公钥']] as const).map(([field, label]) =>
            <div key={field} className="field">
              <label htmlFor={field}>{label}</label>
              <input id={field} {...register(field)} type="password" autoComplete="new-password" spellCheck={false}
                placeholder={saved.hasKeys ? '已设置，留空保留' : '粘贴沙箱密钥'} aria-invalid={!!errors[field]}/>
              {errors[field] && <small role="alert">{errors[field].message}</small>}
            </div>)}
          <p>保存后不回显密钥。更换密钥、应用或卖家时，需同时填写两项密钥。</p>
        </div>
      </section>
    </fieldset>
    <section className="surface settings-body">
      <h2 className="text-sm">回调地址</h2>
      {([['异步通知地址', saved.notifyUrl], ['支付返回地址', saved.returnUrl]] as const).map(([label, url]) =>
        <label key={label} className="field">{label}
          <input className="mono" readOnly value={url} placeholder="未配置用户站点地址" onFocus={e => e.currentTarget.select()}/>
        </label>)}
      <p>本机测试可在订单详情查单，无需公开管理端。扫码支付会自动查单。要接收异步通知，请确保支付宝沙箱能从公网访问通知地址。</p>
    </section>
    {stale && <Notice warn>支付配置已被其他管理员更新。重新载入将放弃当前修改。
      <button type="button" className="text-link ml-1" disabled={loading} onClick={async () => {
        const latest = await reload()
        if (latest && latest.revision !== saved.revision) restore(latest)
      }}><RefreshCw size={14}/>重新载入</button>
    </Notice>}
    {errors.root && <Notice warn>{errors.root.message}</Notice>}
    <div className="settings-actions">
      <div className="field">
        <label htmlFor="alipay-reason">操作原因</label>
        <input id="alipay-reason" {...register('reason')} placeholder="记入审计日志，请勿填写密钥" disabled={isSubmitting}
          aria-invalid={!!errors.reason}/>
        {errors.reason && <small role="alert">{errors.reason.message}</small>}
      </div>
      <div className="actions">
        {success && !stale && <span role="status" className="ready"><Check size={15}/>支付配置已保存</span>}
        <Button variant="outline" disabled={isSubmitting || stale || !Object.keys(dirtyFields).length}
          onClick={() => restore(saved)}>撤销修改</Button>
        <Button type="submit" loading={isSubmitting} disabled={!changed || stale}>保存配置</Button>
      </div>
    </div>
  </form>
}
