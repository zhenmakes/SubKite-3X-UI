// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Check, RefreshCw, Wallet, Webhook } from 'lucide-react'
import { operations, query, SettingsConflict, useEpusdtSettings, type Model, type User } from './api/admin'
import { epusdtDefaults, epusdtInput, type EpusdtForm } from './epusdt-input'
import { PaymentEnvironment } from './payment-environment'
import { Button, Failure, Loader, Notice } from './ui'

type Saved = Model['EpusdtSettings']

export function EpusdtSettings({user}: {user: User}) {
  const {data, error, refetch, isFetching} = useEpusdtSettings(user)
  if (!data) return error ? <Failure error={error} retry={refetch}/> : <Loader/>
  return <>
    {error && <Failure error={error} retry={refetch}/>}
    <EpusdtEditor user={user} current={data} loading={isFetching} reload={async () => (await refetch()).data}/>
  </>
}

function EpusdtEditor({user, current, loading, reload}: {
  user: User; current: Saved; loading: boolean; reload: () => Promise<Saved | undefined>
}) {
  const [saved, setSaved] = useState(current)
  const [success, setSuccess] = useState(false)
  const [conflict, setConflict] = useState(false)
  const {control, register, reset, resetField, setError, handleSubmit, formState: {errors, dirtyFields, isSubmitting}} =
    useForm<EpusdtForm, unknown, Model['UpdateEpusdtSettings']>({
      resolver: zodResolver(epusdtInput(saved)),
      defaultValues: epusdtDefaults(saved),
    })
  const enabled = useWatch({control, name: 'enabled'})
  const stale = conflict || current.revision !== saved.revision
  const changed = Object.keys(dirtyFields).some(key => key !== 'reason' && key !== 'confirmLive')
  const restore = (next: Saved) => {
    setSaved(next)
    reset(epusdtDefaults(next))
    setConflict(false)
    setSuccess(false)
  }
  const submit = handleSubmit(async body => {
    if (stale || !changed || query.getQueryData<User>(['me'])?.id !== user.id) return
    resetField('secretKey')
    resetField('confirmLive')
    try {
      // Keep credentials out of the mutation cache.
      const next = await operations.updateEpusdt(body)
      const key = ['admin', user.id, 'epusdt']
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
      } else setError('root', {message: '未能保存 EPUSDT 配置。请检查站点地址和商户信息，重新填写密钥后提交。'})
    }
  }, invalid => {
    if (invalid.secretKey) resetField('secretKey', {keepError: true})
    for (const field of ['gatewayUrl', 'pid', 'reason'] as const) {
      if (invalid[field]?.message?.includes('密钥')) resetField(field, {keepError: true})
    }
  })

  return <form aria-label="EPUSDT 配置" className="settings" onSubmit={submit} noValidate autoComplete="off"
    aria-busy={isSubmitting} onChange={() => setSuccess(false)}>
    <PaymentEnvironment saved={saved} sandbox={false} disabled={isSubmitting}
      enable={register('enabled', {onChange: () => resetField('confirmLive')})}
      confirm={register('confirmLive')} needsConfirmation={enabled && changed} error={errors.confirmLive?.message}/>
    <fieldset disabled={isSubmitting} className="settings-grid">
      <section className="surface">
        <header><Wallet size={17} aria-hidden/><h2>EPUSDT · USDT (TRC20)</h2></header>
        <div className="settings-body">
          <p>订单以人民币计价。用户前往 EPUSDT 收银台，按页面显示的 USDT 金额转账。</p>
          <div className="field">
            <label htmlFor="epusdt-gateway">网关地址</label>
            <input id="epusdt-gateway" type="url" {...register('gatewayUrl')} spellCheck={false}
              placeholder="https://pay.example.com" aria-invalid={!!errors.gatewayUrl}/>
            {errors.gatewayUrl && <small role="alert">{errors.gatewayUrl.message}</small>}
          </div>
          <div className="field">
            <label htmlFor="epusdt-pid">商户编号 PID</label>
            <input id="epusdt-pid" {...register('pid')} spellCheck={false} aria-invalid={!!errors.pid}/>
            {errors.pid && <small role="alert">{errors.pid.message}</small>}
          </div>
          <div className="field">
            <label htmlFor="epusdt-secret">商户密钥</label>
            <input id="epusdt-secret" {...register('secretKey')} type="password" autoComplete="new-password" spellCheck={false}
              placeholder={saved.hasSecret ? '已设置，留空保留' : '填写商户密钥'} aria-invalid={!!errors.secretKey}/>
            {errors.secretKey && <small role="alert">{errors.secretKey.message}</small>}
          </div>
          <p>保存后不回显密钥。更换网关或商户编号时，需重新填写对应的商户密钥。</p>
        </div>
      </section>
      <section className="surface">
        <header><Webhook size={17} aria-hidden/><h2>回调地址</h2></header>
        <div className="settings-body">
          <p>请确保 EPUSDT 可从公网访问异步通知地址。系统收到通知并验签后才会确认付款。</p>
          {([['异步通知地址', saved.notifyUrl], ['支付返回地址', saved.returnUrl]] as const).map(([label, url]) =>
            <label key={label} className="field">{label}
              <input className="mono" readOnly value={url} placeholder="未配置用户站点地址" onFocus={e => e.currentTarget.select()}/>
            </label>)}
          <p>停用渠道后，已有交易仍可接收付款通知。</p>
        </div>
      </section>
    </fieldset>
    {stale && <Notice warn>EPUSDT 配置已被其他管理员更新。重新载入将放弃当前修改。
      <button type="button" className="text-link ml-1" disabled={loading} onClick={async () => {
        const latest = await reload()
        if (latest && latest.revision !== saved.revision) restore(latest)
      }}><RefreshCw size={14}/>重新载入</button>
    </Notice>}
    {errors.root && <Notice warn>{errors.root.message}</Notice>}
    <div className="settings-actions">
      <div className="field">
        <label htmlFor="epusdt-reason">操作原因</label>
        <input id="epusdt-reason" {...register('reason')} placeholder="记入审计日志，请勿填写密钥" disabled={isSubmitting}
          aria-invalid={!!errors.reason}/>
        {errors.reason && <small role="alert">{errors.reason.message}</small>}
      </div>
      <div className="actions">
        {success && !stale && <span role="status" className="ready"><Check size={15}/>EPUSDT 配置已保存</span>}
        <Button variant="outline" disabled={isSubmitting || stale || !Object.keys(dirtyFields).length}
          onClick={() => restore(saved)}>撤销修改</Button>
        <Button type="submit" loading={isSubmitting} disabled={!changed || stale}>保存配置</Button>
      </div>
    </div>
  </form>
}
