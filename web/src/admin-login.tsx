// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useNavigate } from '@tanstack/react-router'
import { ArrowRight, ShieldCheck } from 'lucide-react'
import { operations, setSession, type SiteSettings } from './api/client'
import { allowedRole } from './entry'
import { adminLocation, useAdminSection } from './admin-sections'
import { Kite } from './kite'
import { CredentialFields } from './sign-in'
import { useCredentials } from './credentials'
import { ThemePicker } from './theme'
import { Button, Legal, SiteLogo } from './ui'
import './setup.css'

export function AdminLogin({site}: {site?: SiteSettings}) {
  const form = useCredentials()
  const section = useAdminSection()
  const navigate = useNavigate()
  const {formState: {isSubmitting}, setError, setValue, handleSubmit} = form
  const submit = handleSubmit(async input => {
    try {
      const user = await operations.login(input)
      if (!allowedRole(user.role)) throw new Error('此页面仅限管理员或客服使用。')
      await setSession(user)
      await navigate({...adminLocation(user.role === 'admin' ? section.id : 'overview'), replace: true})
    } catch (err) {
      setValue('password', '')
      setError('root', {message: err instanceof Error ? err.message : '未能登录，请重试。'})
    }
  })
  return <div className="setup staff-login">
    <header>
      <span className="logo"><SiteLogo url={site?.logoUrl}/><span>{site?.siteName || 'SubKite'}</span></span>
      <span className="setup-label">管理后台</span>
      <ThemePicker/>
    </header>
    <main className="surface setup-card">
      <div className="setup-welcome">
        <p>运营与客服工作台</p>
        <div className="setup-database"><ShieldCheck size={16} aria-hidden/>仅限授权账号访问</div>
        <Kite/>
      </div>
      <div className="setup-panel">
        <h1>登录管理后台</h1>
        <p className="subtext mt-2 mb-6">请使用管理员或客服账号登录。</p>
        <form className="form-grid" noValidate aria-busy={isSubmitting} onSubmit={submit}>
          <CredentialFields form={form}/>
          <Button type="submit" size="lg" loading={isSubmitting}>
            {isSubmitting ? '正在登录…' : <>登录 <ArrowRight size={16} aria-hidden/></>}
          </Button>
        </form>
      </div>
    </main>
    <footer className="site-footer"><Legal/></footer>
  </div>
}
