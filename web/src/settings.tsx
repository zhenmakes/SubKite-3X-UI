// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Check, Globe2, Mail, RefreshCw } from 'lucide-react'
import {
  operations, query, SettingsConflict, useAdminSettings,
  type AdminSettings, type SiteSettings, type UpdateSettingsRequest, type User,
} from './api/admin'
import { settingsDefaults, settingsInput, type SettingsForm } from './settings-input'
import { MailCenter, TestMail } from './mail-center'
import { Button, Failure, Loader, Notice, SiteLogo } from './ui'
import './settings.css'

export function Settings({user}: {user: User}) {
  const {data, error, refetch, isFetching} = useAdminSettings(user)
  if (!data) return error ? <Failure error={error} retry={refetch}/> : <Loader/>
  return <>
    {error && <Failure error={error} retry={refetch}/>}
    <SettingsEditor user={user} current={data} loading={isFetching} reload={async () => (await refetch()).data}/>
    {user.role === 'admin' && <MailCenter user={user}/>}
  </>
}

function SettingsEditor({user, current, loading, reload}: {
  user: User; current: AdminSettings; loading: boolean; reload: () => Promise<AdminSettings | undefined>
}) {
  // Keep the revision being edited stable, even when another tab refreshes the query.
  const [saved, setSaved] = useState(current)
  const {control, register, reset, setValue, setError, handleSubmit, formState: {errors, dirtyFields, isSubmitting}} =
    useForm<SettingsForm, unknown, UpdateSettingsRequest>({
      resolver: zodResolver(settingsInput(saved)),
      defaultValues: settingsDefaults(saved),
    })
  const [success, setSuccess] = useState(false)
  const [conflict, setConflict] = useState(false)
  const changed = Object.keys(dirtyFields).some(key => key !== 'reason')
  const stale = conflict || saved.revision !== current.revision
  const clear = useWatch({control, name: 'smtp.clearPassword'})
  const smtp = useWatch({control, name: 'smtp.enabled'})
  const verify = useWatch({control, name: 'verifyRegistration'})
  const recovery = useWatch({control, name: 'passwordRecovery'})
  const registration = useWatch({control, name: 'registrationEnabled'})
  const paused = useWatch({control, name: 'orderingPaused'})
  const smtpErrors = errors.smtp
  const restore = (next: AdminSettings) => {
    setSaved(next)
    reset(settingsDefaults(next))
    setSuccess(false)
    setConflict(false)
  }
  const applySettings = async (next: AdminSettings) => {
    await query.cancelQueries({queryKey: ['site']})
    const {siteName, logoUrl, registrationEnabled, orderingPaused = false, verifyRegistration, passwordRecovery} = next
    query.setQueryData<SiteSettings>(['site'], site => ({...site, siteName, logoUrl, registrationEnabled,
      orderingPaused, verifyRegistration, passwordRecovery}))
    restore(next)
  }
  const submit = handleSubmit(async body => {
    if (!changed || stale) return
    try {
      // A write-only password must never enter the query or mutation cache.
      const next = await operations.updateSettings(body)
      const key = ['admin', user.id, 'settings']
      await query.cancelQueries({queryKey: key})
      if (query.getQueryData<User>(['me'])?.id !== user.id) return
      query.setQueryData(key, next)
      void query.invalidateQueries({queryKey: ['admin', user.id, 'audit']})
      void query.invalidateQueries({queryKey: ['admin', user.id, 'mail']})
      await applySettings(next)
      setSuccess(true)
    } catch (e) {
      if (e instanceof SettingsConflict) setConflict(true)
      else setError('root', {message: e instanceof Error ? e.message : '未能保存设置，请重试。'})
    }
  })

  return <form className="settings" aria-label="系统设置" onSubmit={submit} noValidate autoComplete="off"
    aria-busy={isSubmitting} onChange={() => setSuccess(false)}>
    <fieldset disabled={isSubmitting} className="settings-grid">
      <section className="surface">
        <header><Globe2 size={17} aria-hidden/><h2>站点信息</h2></header>
        <div className="settings-body">
          <div className="field">
            <label htmlFor="site-name">站点名称</label>
            <div className="settings-brand"><SiteLogo url={saved.logoUrl}/>
              <input id="site-name" {...register('siteName')} placeholder="SubKite" aria-invalid={!!errors.siteName}/>
            </div>
            {errors.siteName && <small role="alert">{errors.siteName.message}</small>}
          </div>
          <div className="field">
            <label htmlFor="logo-url">Logo 地址</label>
            <input id="logo-url" {...register('logoUrl')} placeholder="https://example.org/logo.svg" spellCheck={false}
              aria-invalid={!!errors.logoUrl} aria-describedby="logo-help"/>
            {errors.logoUrl && <small role="alert">{errors.logoUrl.message}</small>}
            <p id="logo-help">支持 HTTPS 地址或以 / 开头的站内路径。留空使用默认图标。</p>
          </div>
          <div className="registration-option">
            <label className="settings-switch">开放注册
              <input type="checkbox" role="switch" {...register('registrationEnabled')}/>
            </label>
            <p>{registration ? '访客可以使用邮箱创建账号。' : '仅限已有账号登录。'}</p>
            <div className="mail-switches">
              <label className="settings-switch">注册邮箱验证码
                <input type="checkbox" role="switch" {...register('verifyRegistration')}
                  aria-describedby="mail-help" disabled={!smtp && !verify}/>
              </label>
              <label className="settings-switch">邮箱找回密码
                <input type="checkbox" role="switch" {...register('passwordRecovery')}
                  aria-describedby="mail-help recovery-help" disabled={!smtp && !recovery}/>
              </label>
            </div>
            <p id="recovery-help">密码找回也适用于已有用户和客服，不适用于管理员。启用前请先核实历史账号的邮箱归属。</p>
            <p id="mail-help">{smtp ? '仅对用户中心生效。建议先确认测试邮件能够送达。' : '使用邮箱验证或找回密码需启用 SMTP。'}</p>
          </div>
          <div className="registration-option">
            <label className="settings-switch">暂停下单
              <input type="checkbox" role="switch" aria-describedby="ordering-help" {...register('orderingPaused')}/>
            </label>
            <p id="ordering-help" aria-live="polite">
              {dirtyFields.orderingPaused && '保存后，'}
              {paused
                ? '用户无法新购、续费或加购流量。待处理订单仍可取消，已开通的权益继续交付。'
                : '用户可以新购、续费和加购流量。'}
            </p>
          </div>
        </div>
      </section>
      <section className="surface">
        <header><Mail size={17} aria-hidden/><h2>邮件服务</h2>
          <label className="settings-switch">启用 SMTP
            <input type="checkbox" role="switch" {...register('smtp.enabled')}/>
          </label>
        </header>
        <div className="settings-body">
          {smtpErrors?.enabled && !smtp && (verify || recovery) && <Notice warn>{smtpErrors.enabled.message}</Notice>}
          <div className="settings-pair server-address">
            <div className="field">
              <label htmlFor="smtp-host">SMTP 主机</label>
              <input id="smtp-host" {...register('smtp.host')} placeholder="smtp.example.org" spellCheck={false}
                aria-invalid={!!smtpErrors?.host}/>
              {smtpErrors?.host && <small role="alert">{smtpErrors.host.message}</small>}
            </div>
            <div className="field">
              <label htmlFor="smtp-port">端口</label>
              <input id="smtp-port" {...register('smtp.port')} inputMode="numeric" maxLength={5} aria-invalid={!!smtpErrors?.port}/>
              {smtpErrors?.port && <small role="alert">{smtpErrors.port.message}</small>}
            </div>
          </div>
          <div className="settings-pair">
            <label className="field">加密方式
              <select {...register('smtp.tlsMode')}>
                <option value="starttls">STARTTLS</option>
                <option value="tls">TLS</option>
              </select>
            </label>
            <div className="field">
              <label htmlFor="smtp-from">发件邮箱</label>
              <input id="smtp-from" {...register('smtp.fromAddress')} type="email" placeholder="mail@example.org"
                aria-invalid={!!smtpErrors?.fromAddress}/>
              {smtpErrors?.fromAddress && <small role="alert">{smtpErrors.fromAddress.message}</small>}
            </div>
          </div>
          <div className="settings-pair">
            <div className="field">
              <label htmlFor="smtp-user">用户名</label>
              <input id="smtp-user" {...register('smtp.username')} placeholder="匿名连接可留空" spellCheck={false}
                aria-invalid={!!smtpErrors?.username}/>
              {smtpErrors?.username && <small role="alert">{smtpErrors.username.message}</small>}
            </div>
            <div className="field">
              <label htmlFor="smtp-password">SMTP 密码</label>
              <input id="smtp-password" {...register('smtp.password')} type="password" autoComplete="new-password"
                placeholder={clear ? '保存后清除' : saved.smtp.hasPassword ? '已设置，留空保留' : '尚未设置'}
                disabled={clear} aria-invalid={!!smtpErrors?.password}/>
              {smtpErrors?.password && <small role="alert">{smtpErrors.password.message}</small>}
              {saved.smtp.hasPassword && <label className="clear-password">
                <input type="checkbox" {...register('smtp.clearPassword', {onChange: event => {
                  if (event.target.checked) setValue('smtp.password', '', {shouldDirty: true, shouldValidate: true})
                }})}/>清除已存密码
              </label>}
            </div>
          </div>
          {user.role === 'admin' && <TestMail user={user} revision={saved.revision}
            disabled={!saved.smtp.enabled || stale || changed || isSubmitting} needsSave={changed}/>}
        </div>
      </section>
    </fieldset>
    {stale && <Notice warn>设置已被其他管理员更新。重新载入将放弃当前修改。
      <button type="button" className="text-link ml-1" disabled={loading} onClick={async () => {
        const latest = await reload()
        if (latest && latest.revision !== saved.revision) await applySettings(latest)
      }}><RefreshCw size={14}/>重新载入</button>
    </Notice>}
    {errors.root && <Notice warn>{errors.root.message}</Notice>}
    <div className="settings-actions">
      <div className="field">
        <label htmlFor="settings-reason">操作原因</label>
        <input id="settings-reason" {...register('reason')} placeholder="请填写 2 至 300 字，将记入审计日志" disabled={isSubmitting}
          aria-invalid={!!errors.reason}/>
        {errors.reason && <small role="alert">{errors.reason.message}</small>}
      </div>
      <div className="actions">
        {success && !stale && <span role="status" className="ready"><Check size={15}/>设置已保存</span>}
        <Button variant="outline" disabled={isSubmitting || stale || !Object.keys(dirtyFields).length}
          onClick={() => restore(saved)}>撤销修改</Button>
        <Button type="submit" loading={isSubmitting} disabled={!changed || stale}>保存设置</Button>
      </div>
    </div>
  </form>
}
