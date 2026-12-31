// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Check, CreditCard, KeyRound, RefreshCw } from 'lucide-react'
import { operations, query, SettingsConflict, useAlipaySettings, type Model, type User } from './api/admin'
import { alipayAccount, alipayDefaults, alipayInput, type AlipayForm } from './alipay-input'
import { PaymentEnvironment } from './payment-environment'
import { StripeSettings } from './stripe-settings'
import { Button, Failure, Loader, Notice } from './ui'
import './settings.css'

type Saved = Model['AlipaySettings']

export function Payments({user}: {user: User}) {
  const [stripe, setStripe] = useState(false)
  return <>
    <div className="inbox-switch w-fit mb-4 text-sm" role="group" aria-label="选择支付渠道">
      <button type="button" aria-pressed={!stripe} onClick={() => setStripe(false)}>支付宝</button>
      <button type="button" aria-pressed={stripe} onClick={() => setStripe(true)}>Stripe</button>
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
  const {control, register, reset, resetField, setError, handleSubmit, formState: {errors, dirtyFields, isSubmitting}} =
    useForm<AlipayForm, unknown, Model['UpdateAlipaySettings']>({
      resolver: zodResolver(alipayInput(saved)),
      defaultValues: alipayDefaults(saved),
    })
  const [sandbox, enabled] = useWatch({control, name: ['sandbox', 'enabled']})
  const account = alipayAccount(saved, sandbox)
  const stale = conflict || current.revision !== saved.revision
  const changed = Object.keys(dirtyFields).some(key => key !== 'reason' && key !== 'confirmLive')
  const restore = (next: Saved) => {
    setSaved(next)
    reset(alipayDefaults(next))
    setConflict(false)
    setSuccess(false)
  }
  const submit = handleSubmit(async body => {
    if (stale || !changed || query.getQueryData<User>(['me'])?.id !== user.id) return
    resetField('confirmLive')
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

  return <form aria-label="支付宝配置" className="settings" onSubmit={submit} noValidate autoComplete="off"
    aria-busy={isSubmitting} onChange={() => setSuccess(false)}>
    <PaymentEnvironment saved={saved} sandbox={sandbox} disabled={isSubmitting}
      onSwitch={mode => reset({...alipayDefaults(saved, mode), enabled}, {keepDefaultValues: true})}
      enable={register('enabled', {onChange: () => resetField('confirmLive')})}
      confirm={register('confirmLive')} needsConfirmation={!sandbox && enabled && changed} error={errors.confirmLive?.message}/>
    <fieldset disabled={isSubmitting} className="settings-grid">
      <section className="surface">
        <header><CreditCard size={17} aria-hidden/><h2>支付宝应用</h2></header>
        <div className="settings-body">
          <p>支持电脑网站、手机网站和扫码支付。停用或切换环境后，已有交易仍按原配置接收通知和查单。</p>
          {([['appId', 'APP ID'], ['sellerId', '卖家 UID']] as const).map(([field, label]) =>
            <div key={field} className="field">
              <label htmlFor={field}>{label}</label>
              <input id={field} {...register(field)} inputMode="numeric" placeholder={sandbox ? '填写沙箱应用的编号' : '填写生产应用的编号'}
                aria-invalid={!!errors[field]}/>
              {errors[field] && <small role="alert">{errors[field].message}</small>}
            </div>)}
        </div>
      </section>
      <section className="surface">
        <header><KeyRound size={17} aria-hidden/><h2>签名与验签</h2>
          <span className={'status ml-auto ' + (account.hasKeys ? 'ok' : 'off')}>{account.hasKeys ? '已配置密钥' : '未配置密钥'}</span>
        </header>
        <div className="settings-body">
          <p>使用 RSA2，支持 PEM 或 Base64 格式，密钥长度至少 2048 位。请使用支付宝提供的公钥，勿填应用公钥。</p>
          {([['privateKey', '应用私钥'], ['alipayPublicKey', '支付宝公钥']] as const).map(([field, label]) =>
            <div key={field} className="field">
              <label htmlFor={field}>{label}</label>
              <input id={field} {...register(field)} type="password" autoComplete="new-password" spellCheck={false}
                placeholder={account.hasKeys ? '已设置，留空保留' : sandbox ? '粘贴沙箱密钥' : '粘贴生产密钥'} aria-invalid={!!errors[field]}/>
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
      <p>{sandbox && '本机测试可在订单详情查单。'}扫码支付会自动查单。请确保支付宝能从公网访问异步通知地址，无需公开管理端。</p>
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
