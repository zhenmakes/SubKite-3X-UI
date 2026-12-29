// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation } from '@tanstack/react-query'
import { Check, KeyRound, Monitor, MonitorSmartphone, Smartphone } from 'lucide-react'
import { useForm } from 'react-hook-form'
import type { z } from 'zod'
import {
  operations, query, refreshAfterPasswordChange, useBrowserSessions, WrongPassword,
  type BrowserSession, type User,
} from './api/client'
import { changePassword } from './credentials'
import { dateTime } from './domain'
import { Button, Failure, Loader, Modal, Notice } from './ui'
import './security.css'

const fields = [
  ['currentPassword', '当前密码', 'current-password'],
  ['newPassword', '新密码', 'new-password'],
  ['confirmPassword', '确认新密码', 'new-password'],
] as const

export function Security({user}: {user: User}) {
  const sessions = useBrowserSessions(user)
  const [target, setTarget] = useState<BrowserSession | 'others'>()
  const [updated, setUpdated] = useState(false)
  const revoke = useMutation({
    mutationFn: (scope: 'others' | {id: string}) => scope === 'others'
      ? operations.revokeOtherSessions() : operations.revokeSession(scope.id),
    onSettled: async () => {
      // Another browser may have signed out while this confirmation was open.
      await query.invalidateQueries({queryKey: ['sessions', user.id]})
      setTarget(undefined)
    },
  })
  const {register, handleSubmit, reset, setError, setValue, formState: {errors, isSubmitting}} =
    useForm<z.input<typeof changePassword>, unknown, z.output<typeof changePassword>>({
      resolver: zodResolver(changePassword),
      defaultValues: {currentPassword: '', newPassword: '', confirmPassword: ''},
    })

  // Never put a password in a query key, the mutation cache or router state.
  const submit = handleSubmit(async body => {
    if (revoke.isPending) return
    setUpdated(false)
    try {
      await operations.changePassword(body)
      reset()
      revoke.reset()
      setUpdated(true)
      await refreshAfterPasswordChange(user)
    } catch (error) {
      if (error instanceof WrongPassword) {
        setValue('currentPassword', '')
        setError('currentPassword', {message: error.message}, {shouldFocus: true})
      } else {
        setError('root', {message: error instanceof Error ? error.message : '未能修改密码，请稍后重试。'})
      }
    }
  })
  const busy = isSubmitting || revoke.isPending
  const canRevoke = !busy && !sessions.isFetching && !sessions.error
  const others = sessions.data?.some(session => !session.current)
  return <div className="security">
    <section className="surface" aria-label="登录密码">
      <header><KeyRound size={17} aria-hidden/><h2>登录密码</h2></header>
      <form className="form-grid password-form" noValidate onSubmit={submit} onChange={() => setUpdated(false)}>
        <p>当前账号 <strong>{user.email}</strong></p>
        <input type="hidden" autoComplete="username" name="username" value={user.email}/>
        {fields.map(([name, label, autoComplete]) => <div key={name} className="field">
          <label htmlFor={name}>{label}</label>
          <input type="password" id={name} autoComplete={autoComplete} {...register(name)} readOnly={busy}
            aria-invalid={!!errors[name]} aria-describedby={errors[name] ? name + '-error' : name === 'newPassword' ? 'password-help' : undefined}/>
          {errors[name] && <small id={name + '-error'} role="alert">{errors[name].message}</small>}
          {name === 'newPassword' && <p id="password-help">须与当前密码不同，至少 8 个字符，最多 72 个 UTF-8 字节。</p>}
        </div>)}
        {!updated && <p>修改后，仅当前浏览器保持登录。</p>}
        {errors.root && <Notice warn>{errors.root.message}</Notice>}
        {updated && <div className="security-confirmed" role="status"><Check size={16} aria-hidden/>
          密码已更新。当前浏览器仍保持登录，其他会话已退出。</div>}
        <Button type="submit" loading={isSubmitting} disabled={revoke.isPending}>保存新密码</Button>
      </form>
    </section>
    <section className="surface" aria-label="登录会话">
      <header>
        <MonitorSmartphone size={17} aria-hidden/><h2>登录会话</h2>
        {sessions.data && <span>{sessions.data.length}</span>}
        <Button variant="outline" size="sm" disabled={!others || !canRevoke}
          onClick={() => { revoke.reset(); setTarget('others') }}>退出其他会话</Button>
      </header>
      <div className="session-info">
        <p>设备名称由浏览器提供。退出当前会话，请用头像旁的「退出登录」。</p>
        {revoke.error && <Failure error={revoke.error}/>}
        {revoke.isSuccess && <div className="security-confirmed" role="status"><Check size={16} aria-hidden/>
          {revoke.data.revoked ? '已退出 ' + revoke.data.revoked + ' 个登录会话。' : '当前没有其他登录会话。'}
        </div>}
        {sessions.error && <Failure error={sessions.error} retry={sessions.refetch}/>}
      </div>
      {sessions.isPending ? <Loader/> : sessions.data && (sessions.data.length ?
        <ul className="session-list">
          {sessions.data.map(session => <li key={session.id}>
            <SessionRow session={session} disabled={!canRevoke}
              select={() => { revoke.reset(); setTarget(session) }}/>
          </li>)}
        </ul> : <p className="session-empty" role="status">暂无有效的登录会话，请刷新列表。</p>)}
    </section>
    {target && <Modal close={() => setTarget(undefined)} busy={revoke.isPending}
      title={target === 'others' ? '退出其他会话' : '退出此会话'}
      description={target === 'others' ? '将结束除当前浏览器外的所有登录会话。'
        : target.device + ' · 登录于 ' + dateTime(target.createdAt)}>
      <Notice warn>退出后，需要重新登录才能访问账户。当前浏览器不受影响。</Notice>
      <div className="actions justify-end mt-5">
        <Button variant="outline" disabled={revoke.isPending} onClick={() => setTarget(undefined)}>取消</Button>
        <Button variant="danger" loading={revoke.isPending}
          onClick={() => revoke.mutate(target === 'others' ? target : {id: target.id})}>确认退出</Button>
      </div>
    </Modal>}
  </div>
}

function SessionRow({session, disabled, select}: {
  session: BrowserSession; disabled: boolean; select: () => void
}) {
  const Icon = /^(iOS|Android)/.test(session.device) ? Smartphone : Monitor
  return <article aria-label={session.device} className="session-row">
    <span className="session-device"><Icon size={17} aria-hidden/></span>
    <h3>{session.device}</h3>
    {session.current ? <span className="status ok"><i/>当前浏览器</span>
      : <button className="help-link" onClick={select} disabled={disabled}>退出此会话</button>}
    <div>
      <span>登录于 <time dateTime={session.createdAt}>{dateTime(session.createdAt)}</time></span>
      <span>到期于 <time dateTime={session.expiresAt}>{dateTime(session.expiresAt)}</time></span>
    </div>
  </article>
}
