// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { useNavigate } from '@tanstack/react-router'
import { ArrowRight, CircleCheck, Eye, EyeOff, LockKeyhole, RefreshCw } from 'lucide-react'
import { useForm } from 'react-hook-form'
import type { z } from 'zod'
import { operations, query, setSession, type SetupStatus } from './api/admin'
import { setupCredentials } from './credentials'
import { Kite } from './kite'
import { ThemePicker } from './theme'
import { Button, Legal, Notice } from './ui'
import './setup.css'

export default function Setup({status, retry, checking}: {status: SetupStatus; retry: () => void; checking: boolean}) {
  return <div className="setup">
    <header>
      <span className="logo"><img src="/mark.svg" width={32} height={32} alt=""/>SubKite</span>
      <span className="setup-label">首次安装</span>
      <ThemePicker/>
    </header>
    <main className="surface setup-card">
      <div className="setup-welcome">
        <p>欢迎使用 SubKite</p>
        <div className="setup-database">
          <CircleCheck size={16} className="ready" aria-hidden/>
          {status.database === 'sqlite' ? 'SQLite' : 'PostgreSQL'} 数据库已就绪
        </div>
        <Kite/>
      </div>
      <div className="setup-panel">
        {status.webSetupAllowed ? <CreateAdmin status={status}/> : <>
          <LockKeyhole size={26} className="dimmed mb-4" aria-hidden/>
          <h1>当前入口不允许安装</h1>
          <p className="subtext mt-2">请在服务器上通过命令行创建首位管理员，或配置安装令牌 <code>SETUP_TOKEN</code> 并重启服务。</p>
          <Button variant="outline" className="mt-6" onClick={retry} loading={checking}>
            {checking ? '正在检查…' : <><RefreshCw size={16}/>重新检查</>}
          </Button>
        </>}
      </div>
    </main>
    <footer className="site-footer"><Legal/></footer>
  </div>
}

function CreateAdmin({status}: {status: SetupStatus}) {
  const navigate = useNavigate()
  const [visible, setVisible] = useState(false)
  const {register, handleSubmit, formState: {errors, isSubmitting}, setError} = useForm<z.infer<typeof setupCredentials>>({
    resolver: zodResolver(setupCredentials),
    shouldUnregister: true,
  })
  const submit = handleSubmit(async ({email, password, token}) => {
    try {
      const user = await operations.setup({email, password, token})
      await setSession(user)
      await navigate({href: '/admin', replace: true})
      query.setQueryData<SetupStatus>(['setup'], {...status, initialized: true, tokenRequired: false, webSetupAllowed: false})
    } catch (err) {
      setError('root', {message: err instanceof Error ? err.message : '未能完成安装，请重试。'})
    }
  })
  return <>
    <h1>创建管理员</h1>
    <p className="subtext mt-2 mb-6">首位管理员可以管理用户、套餐和订单。</p>
    <form onSubmit={submit} className="form-grid" noValidate aria-busy={isSubmitting}>
      <div className="field">
        <label htmlFor="admin-email">管理员邮箱</label>
        <input id="admin-email" {...register('email')} type="email" autoComplete="username" placeholder="admin@example.org"
          required readOnly={isSubmitting} aria-invalid={!!errors.email} aria-describedby={errors.email && 'email-error'}/>
        {errors.email && <small id="email-error" role="alert">{errors.email.message}</small>}
      </div>
      <div className="field">
        <label htmlFor="admin-password">密码</label>
        <div className="relative flex items-center">
          <input id="admin-password" {...register('password')} type={visible ? 'text' : 'password'} autoComplete="new-password"
            className="pr-12" placeholder="至少 8 个字符" required readOnly={isSubmitting}
            aria-invalid={!!errors.password} aria-describedby={errors.password && 'password-error'}/>
          <button className="input-icon" type="button" aria-label={visible ? '隐藏密码' : '显示密码'} onClick={() => setVisible(!visible)}>
            {visible ? <EyeOff size={18}/> : <Eye size={18}/>}
          </button>
        </div>
        {errors.password && <small id="password-error" role="alert">{errors.password.message}</small>}
      </div>
      <div className="field">
        <label htmlFor="admin-confirm">确认密码</label>
        <input id="admin-confirm" {...register('confirmPassword')} type="password" autoComplete="new-password"
          placeholder="再次输入密码" required readOnly={isSubmitting}
          aria-invalid={!!errors.confirmPassword} aria-describedby={errors.confirmPassword && 'confirm-error'}/>
        {errors.confirmPassword && <small id="confirm-error" role="alert">{errors.confirmPassword.message}</small>}
      </div>
      {status.tokenRequired && <div className="field">
        <label htmlFor="setup-token">安装令牌</label>
        <input id="setup-token" {...register('token')} type="password" autoComplete="off" placeholder="服务器配置的 SETUP_TOKEN"
          required readOnly={isSubmitting} aria-invalid={!!errors.token} aria-describedby={errors.token && 'token-error'}/>
        {errors.token && <small id="token-error" role="alert">{errors.token.message}</small>}
      </div>}
      {errors.root && <Notice warn>{errors.root.message}</Notice>}
      <Button type="submit" size="lg" className="mt-2" loading={isSubmitting}>
        {isSubmitting ? '正在安装…' : <>完成安装并进入后台 <ArrowRight size={16}/></>}
      </Button>
    </form>
  </>
}
