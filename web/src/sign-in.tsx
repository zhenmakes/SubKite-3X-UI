// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useState, type ReactNode } from 'react'
import { Eye, EyeOff } from 'lucide-react'
import type { useCredentials } from './credentials'
import { Notice } from './ui'

export function CredentialFields({form, signup = false, children}: {
  form: ReturnType<typeof useCredentials>; signup?: boolean; children?: ReactNode
}) {
  const [visible, setVisible] = useState(false)
  const {register, formState: {errors, isSubmitting}} = form
  return <>
    <label className="field">邮箱地址
      <input {...register('email')} type="email" autoComplete="username" readOnly={isSubmitting} placeholder="you@example.com" aria-invalid={!!errors.email} />
      {errors.email && <small role="alert">{errors.email.message}</small>}
    </label>
    {children}
    <label className="field">密码
      <span className="relative flex items-center">
        <input {...register('password')} type={visible ? 'text' : 'password'} readOnly={isSubmitting} autoComplete={signup ? 'new-password' : 'current-password'}
          placeholder={signup ? '至少 8 个字符' : '请输入密码'} aria-invalid={!!errors.password} className="pr-12" aria-label="密码" />
        <button className="input-icon" type="button" aria-label={visible ? '隐藏密码' : '显示密码'} onClick={() => setVisible(!visible)}>
          {visible ? <EyeOff size={18}/> : <Eye size={18}/>}
        </button>
      </span>
      {errors.password && <small role="alert">{errors.password.message}</small>}
    </label>
    {errors.root && <Notice warn>{errors.root.message}</Notice>}
  </>
}
