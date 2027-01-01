// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation } from '@tanstack/react-query'
import { ChevronRight, FileText, History, RefreshCw, Send } from 'lucide-react'
import { operations, query, SettingsConflict, useAdminMail, type Model, type User } from './api/admin'
import { dateTime } from './domain'
import { mailInput, mailKinds, mailPlaceholder, mailResult } from './mail-input'
import { useCooldown } from './use-cooldown'
import { Button, Failure, Loader, Modal, Notice } from './ui'

type Template = Model['MailTemplate']

function refreshMail(user: User) {
  void query.invalidateQueries({queryKey: ['admin', user.id, 'mail']})
  void query.invalidateQueries({queryKey: ['admin', user.id, 'audit']})
}

export function TestMail({user, revision, disabled, needsSave}: {
  user: User; revision: number; disabled: boolean; needsSave: boolean
}) {
  const {remaining, start} = useCooldown()
  const send = useMutation({
    mutationFn: operations.testMail,
    onSuccess() { start() },
    onSettled(_, error) {
      refreshMail(user)
      if (error instanceof SettingsConflict) void query.invalidateQueries({queryKey: ['admin', user.id, 'settings']})
    },
  })
  return <div className="registration-option">
    <Button variant="outline" size="sm" loading={send.isPending} disabled={disabled || remaining > 0}
      onClick={() => send.mutate(revision)}>
      <Send size={14}/>{remaining ? remaining + ' 秒后可重发' : '发送测试邮件'}
    </Button>
    <p>{needsSave ? '请先保存设置，再发送测试邮件。' : '使用已保存的 SMTP 配置，发往当前管理员的邮箱。'}</p>
    {send.variables === revision && !needsSave && send.isSuccess && <p role="status">测试邮件已加入队列，请在下方查看发送记录。</p>}
    {send.variables === revision && !needsSave && send.error && <Failure error={send.error}/>}
  </div>
}

export function MailCenter({user}: {user: User}) {
  const {data, isFetching, error, refetch} = useAdminMail(user)
  const [edit, setEdit] = useState<Template>()
  const [saved, setSaved] = useState('')
  if (!data) return error ? <Failure error={error} retry={refetch}/> : <Loader/>
  return <div className="settings mt-5">
    {error && <Failure error={error} retry={refetch}/>}
    <div className="settings-grid mail-grid">
      <section className="surface">
        <header><FileText size={17}/><h2>邮件模板</h2></header>
        <div className="mail-list">
          {data.templates.map(item => <button type="button" key={item.kind} className="mail-template-row"
            aria-label={'编辑' + mailKinds[item.kind] + '模板'} onClick={() => {setSaved(''); setEdit(item)}}>
            <span><strong>{mailKinds[item.kind]}</strong><span className="dimmed">{item.subject}</span></span>
            <ChevronRight size={15} className="dimmed"/>
          </button>)}
        </div>
        {saved && <p className="mail-feedback" role="status">{saved}模板已保存</p>}
      </section>
      <section className="surface">
        <header><History size={17}/><h2>邮件发送记录</h2>
          <Button variant="plain" size="sm" className="ml-auto" disabled={isFetching} onClick={() => refetch()}>
            <RefreshCw size={14} className={isFetching ? 'animate-spin' : ''}/>刷新记录
          </Button>
        </header>
        <DeliveryLog deliveries={data.deliveries}/>
      </section>
    </div>
    {edit && <TemplateEditor template={edit} close={() => setEdit(undefined)}
      stale={data.templates.find(t => t.kind === edit.kind)?.revision !== edit.revision}
      save={() => {setSaved(mailKinds[edit.kind]); setEdit(undefined)}} refresh={() => refreshMail(user)}/>}
  </div>
}

function DeliveryLog({deliveries}: {deliveries: Model['MailDelivery'][]}) {
  if (!deliveries.length) return <p className="mail-feedback">暂无邮件发送记录</p>
  return <div className="mail-list">
    <p>最近 50 条记录。遇到临时故障会自动重试，最多尝试 3 次。</p>
    <ul className="mail-history" tabIndex={0} aria-label="最近发送记录">
      {deliveries.map(delivery => {
        const {label, tone, detail} = mailResult(delivery)
        return <li key={delivery.id}>
          <div><strong>{mailKinds[delivery.kind]}</strong><span className="dimmed">{delivery.recipient}</span></div>
          <span className={'status ' + tone}><i/>{label}</span>
          <p>{dateTime(delivery.updatedAt)} · 已尝试 {delivery.attempts} 次{detail && ' · ' + detail}</p>
        </li>
      })}
    </ul>
  </div>
}

function TemplateEditor({template, stale, close, save, refresh}: {
  template: Template; stale: boolean; close: () => void; save: () => void; refresh: () => void
}) {
  const {kind, revision, subject, body, defaultSubject, defaultBody} = template
  const {register, setValue, handleSubmit, setError, formState: {errors, dirtyFields, isSubmitting}} = useForm({
    resolver: zodResolver(mailInput(kind)), defaultValues: {subject, body, reason: ''},
  })
  const submit = handleSubmit(async values => {
    if (stale || !(dirtyFields.subject || dirtyFields.body)) return
    try {
      await operations.updateMailTemplate({...values, kind, revision})
      save()
    } catch (e) {
      setError('root', {message: e instanceof Error ? e.message : '模板保存失败，请重试。'})
    } finally {
      refresh()
    }
  })
  function restore() {
    setValue('subject', defaultSubject, {shouldDirty: true, shouldValidate: true})
    setValue('body', defaultBody, {shouldDirty: true, shouldValidate: true})
  }
  const placeholder = mailPlaceholder(kind)
  const content = placeholder === '{{code}}' ? '6 位验证码' : '提醒内容'
  return <Modal title={'编辑' + mailKinds[kind] + '模板'} close={close} busy={isSubmitting}
    description={'纯文本邮件。{{site}} 代表站点名称。' + (placeholder && '正文须包含 ' + placeholder + '，发送时将替换为' + content + '。')}>
    <form onSubmit={submit} className="form-grid" noValidate autoComplete="off">
      <label className="field">邮件主题
        <input {...register('subject')} readOnly={isSubmitting} aria-invalid={!!errors.subject}/>
        {errors.subject && <small role="alert">{errors.subject.message}</small>}
      </label>
      <label className="field">邮件正文
        <textarea rows={7} {...register('body')} readOnly={isSubmitting} aria-invalid={!!errors.body}/>
        {errors.body && <small role="alert">{errors.body.message}</small>}
      </label>
      <label className="field">修改原因
        <input {...register('reason')} readOnly={isSubmitting} placeholder="填写 2 至 300 字，将记入审计日志" aria-invalid={!!errors.reason}/>
        {errors.reason && <small role="alert">{errors.reason.message}</small>}
      </label>
      {stale ? <Notice warn>模板已更新，请关闭后重新打开，核对最新内容。</Notice>
        : errors.root && <Notice warn>{errors.root.message}</Notice>}
      <div className="actions justify-between">
        <Button variant="outline" onClick={restore} disabled={stale || isSubmitting}>恢复默认</Button>
        <Button type="submit" loading={isSubmitting} disabled={stale || !(dirtyFields.subject || dirtyFields.body)}>保存模板</Button>
      </div>
    </form>
  </Modal>
}
