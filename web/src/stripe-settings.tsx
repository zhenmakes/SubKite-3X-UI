// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Check, Copy, CreditCard, RefreshCw, Webhook } from 'lucide-react'
import { operations, query, SettingsConflict, useStripeSettings, type Model, type User } from './api/admin'
import { stripeDefaults, stripeInput, type StripeForm } from './stripe-input'
import { Button, Failure, Loader, Notice } from './ui'

type Saved = Model['StripeSettings']

export function StripeSettings({user}: {user: User}) {
  const {data, error, refetch, isFetching} = useStripeSettings(user)
  if (!data) return error ? <Failure error={error} retry={refetch}/> : <Loader/>
  return <>
    {error && <Failure error={error} retry={refetch}/>}
    <StripeEditor user={user} current={data} loading={isFetching} reload={async () => (await refetch()).data}/>
  </>
}

function StripeEditor({user, current, loading, reload}: {
  user: User; current: Saved; loading: boolean; reload: () => Promise<Saved | undefined>
}) {
  const [saved, setSaved] = useState(current)
  const [success, setSuccess] = useState(false)
  const [conflict, setConflict] = useState(false)
  const {control, register, reset, resetField, setError, handleSubmit, formState: {errors, dirtyFields, isSubmitting}} =
    useForm<StripeForm, unknown, Model['UpdateStripeSettings']>({
      resolver: zodResolver(stripeInput(saved)),
      defaultValues: stripeDefaults(saved),
    })
  const remove = useWatch({control, name: 'removeWebhook'})
  const stale = conflict || current.revision !== saved.revision
  const changed = Object.keys(dirtyFields).some(key => key !== 'reason')
  const restore = (next: Saved) => {
    setSaved(next)
    reset(stripeDefaults(next))
    setConflict(false)
    setSuccess(false)
  }
  const submit = handleSubmit(async body => {
    if (stale || !changed || query.getQueryData<User>(['me'])?.id !== user.id) return
    // Never put the request body in React Query's mutation cache.
    resetField('apiKey')
    resetField('webhookSecret')
    try {
      const next = await operations.updateStripe(body)
      const key = ['admin', user.id, 'stripe']
      await query.cancelQueries({queryKey: key})
      if (query.getQueryData<User>(['me'])?.id !== user.id) return
      query.setQueryData(key, next)
      void query.invalidateQueries({queryKey: ['admin', user.id, 'audit']})
      void query.invalidateQueries({queryKey: ['site']})
      restore(next)
      setSuccess(true)
    } catch (e) {
      if (e instanceof SettingsConflict) setConflict(true)
      else if (e instanceof Error && e.message.includes('操作原因')) {
        resetField('reason')
        setError('reason', {message: '操作原因中请勿填写密钥或密钥片段。'})
      }
      else setError('root', {message: '未能保存 Stripe 配置。请检查设置后重新填写密钥并提交。'})
    }
  }, invalid => {
    // Remove an accidentally pasted production key without hiding the error.
    if (invalid.apiKey) resetField('apiKey', {keepError: true})
    if (invalid.webhookSecret) resetField('webhookSecret', {keepError: true})
    if (invalid.reason?.message?.includes('密钥')) resetField('reason', {keepError: true})
  })

  return <form aria-label="Stripe 沙箱配置" className="settings" onSubmit={submit} noValidate autoComplete="off"
    aria-busy={isSubmitting} onChange={() => setSuccess(false)}>
    <Notice warn>仅使用 Stripe 测试环境，不涉及真实资金。请勿上传生产密钥。</Notice>
    <fieldset disabled={isSubmitting} className="settings-grid">
      <section className="surface">
        <header><CreditCard size={17} aria-hidden/><h2>Stripe 沙箱</h2>
          <label className="settings-switch">启用渠道
            <input role="switch" type="checkbox" {...register('enabled')} aria-describedby="stripe-help"/>
          </label>
        </header>
        <div className="settings-body">
          <p id="stripe-help">使用 Stripe 托管收银台测试付款。启用后，新订单有效期为 60 分钟，首次发起支付至少需剩余 31 分钟。</p>
          <div className="field">
            <label htmlFor="stripe-api-key">测试 API 密钥</label>
            <input id="stripe-api-key" {...register('apiKey')} type="password" autoComplete="new-password" spellCheck={false}
              placeholder={saved.hasKey ? '已设置，留空保留' : '填写测试密钥'} aria-invalid={!!errors.apiKey}/>
            {errors.apiKey && <small role="alert">{errors.apiKey.message}</small>}
          </div>
          <p>推荐使用限制性密钥，只授予创建和读取 Checkout 会话所需的权限。保存后不回显密钥。</p>
          <label className="field">支付返回地址
            <input className="mono" readOnly value={saved.returnUrl} onFocus={e => e.currentTarget.select()}/>
          </label>
        </div>
      </section>
      <section className="surface">
        <header><Webhook size={17} aria-hidden/><h2>Webhook</h2>
          <span className={'status ml-auto ' + (saved.hasWebhookSecret ? 'ok' : 'off')}>
            {saved.hasWebhookSecret ? '已配置' : '可选'}
          </span>
        </header>
        <div className="settings-body">
          <p>需要自动接收付款通知时，在 Stripe 测试环境登记下方地址，填写该端点的签名密钥。未配置时，可在订单详情主动查单。</p>
          <WebhookAddress key={saved.webhookUrl} url={saved.webhookUrl}/>
          <div className="field">
            <label htmlFor="stripe-secret">Webhook 签名密钥</label>
            <input id="stripe-secret" {...register('webhookSecret')} type="password" autoComplete="new-password" spellCheck={false}
              disabled={remove} placeholder={saved.hasWebhookSecret ? '已设置，留空保留' : '选填'} aria-invalid={!!errors.webhookSecret}/>
            {errors.webhookSecret && <small role="alert">{errors.webhookSecret.message}</small>}
          </div>
          {saved.hasWebhookSecret && <label className="clear-password">
            <input type="checkbox" {...register('removeWebhook', {onChange: () => resetField('webhookSecret')})}/>
            移除原 Webhook 密钥
          </label>}
        </div>
      </section>
    </fieldset>
    {stale && <Notice warn>Stripe 配置已被其他管理员更新。重新载入将放弃当前修改。
      <button type="button" className="text-link ml-1" disabled={loading} onClick={async () => {
        const latest = await reload()
        if (latest && latest.revision !== saved.revision) restore(latest)
      }}><RefreshCw size={14}/>重新载入</button>
    </Notice>}
    {errors.root && <Notice warn>{errors.root.message}</Notice>}
    <div className="settings-actions">
      <div className="field">
        <label htmlFor="stripe-reason">操作原因</label>
        <input id="stripe-reason" {...register('reason')} placeholder="记入审计日志，请勿填写密钥" disabled={isSubmitting}
          aria-invalid={!!errors.reason}/>
        {errors.reason && <small role="alert">{errors.reason.message}</small>}
      </div>
      <div className="actions">
        {success && !stale && <span role="status" className="ready"><Check size={15}/>Stripe 配置已保存</span>}
        <Button variant="outline" disabled={isSubmitting || stale || !Object.keys(dirtyFields).length}
          onClick={() => restore(saved)}>撤销修改</Button>
        <Button type="submit" loading={isSubmitting} disabled={!changed || stale}>保存配置</Button>
      </div>
    </div>
  </form>
}

function WebhookAddress({url}: {url: string}) {
  const [copied, setCopied] = useState<boolean>()
  async function copy() {
    try {
      await navigator.clipboard.writeText(url)
      setCopied(true)
    } catch { setCopied(false) }
  }
  return <div className="field">
    <label htmlFor="stripe-webhook">Webhook 地址</label>
    <div className="flex gap-2">
      <input id="stripe-webhook" className="mono" readOnly value={url} onFocus={e => e.currentTarget.select()}/>
      <Button aria-label={copied ? '已复制 Webhook 地址' : '复制 Webhook 地址'} disabled={!url} variant="outline" onClick={copy}>
        {copied ? <Check size={16} aria-hidden/> : <Copy size={16} aria-hidden/>}
      </Button>
    </div>
    {copied === false && <p role="status">请选中地址后手动复制。</p>}
  </div>
}
