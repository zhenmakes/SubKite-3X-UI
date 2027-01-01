// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useId, useState } from 'react'
import { useForm, useWatch, type UseFormRegisterReturn } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import type { z } from 'zod'
import { operations, type Model } from './api/customer'
import { resetPassword } from './credentials'
import { useCooldown } from './use-cooldown'
import { Button, Modal, Notice } from './ui'

type CodePurpose = {purpose: Model['EmailCodeRequest']['purpose']; validateEmail: () => Promise<boolean>}
  | {purpose: 'verify'; onSending: (sending: boolean) => void; onFailure: () => void}

export function EmailCode(props: CodePurpose & {
  email: string; input: UseFormRegisterReturn<'code'>; error?: string; disabled: boolean; onSent: () => void
}) {
  const {purpose, email, input, error, disabled, onSent} = props
  const id = useId()
  const {remaining, start} = useCooldown()
  const [sending, setSending] = useState(false)
  const [feedback, setFeedback] = useState<{email: string; error?: string}>()
  const address = email.trim().toLowerCase()
  const current = feedback?.email === address ? feedback : undefined
  const countdown = current && !current.error ? remaining : 0
  async function send() {
    setSending(true)
    if (purpose === 'verify') props.onSending(true)
    try {
      if (purpose === 'verify') await operations.requestVerification()
      else {
        if (!await props.validateEmail()) return
        await operations.emailCode({purpose, email: address})
      }
      setFeedback({email: address})
      onSent()
      start()
    } catch (e) {
      if (purpose === 'verify') props.onFailure()
      setFeedback({email: address, error: e instanceof Error ? e.message : '验证码请求失败，请稍后重试。'})
    } finally {
      if (purpose === 'verify') props.onSending(false)
      setSending(false)
    }
  }
  return <div className="field min-w-0">
    <label htmlFor={id}>邮箱验证码</label>
    <div className="flex gap-2">
      <input {...input} id={id} className="min-w-0" inputMode="numeric" maxLength={6} autoComplete="one-time-code"
        placeholder="6 位数字" readOnly={disabled} aria-invalid={!!error} aria-describedby={id + '-hint'}/>
      <Button variant="outline" disabled={disabled || countdown > 0} loading={sending} onClick={send}>
        {countdown ? countdown + ' 秒后重发' : current && !current.error ? '重新发送' : '发送验证码'}
      </Button>
    </div>
    {error && <small role="alert">{error}</small>}
    {current?.error && <small role="alert">{current.error}</small>}
    <p id={id + '-hint'} role="status" className="dimmed text-xs font-normal leading-5">
      {current && !current.error && (purpose === 'reset' ? '如该邮箱可找回密码，请查收邮件。' : '请查收邮件。')}
      验证码 10 分钟内有效，输错 5 次后失效。
    </p>
  </div>
}

export function PasswordRecovery({email, enabled, back}: {email: string; enabled: boolean; back: (email?: string) => void}) {
  const {control, register, handleSubmit, setError, trigger, clearErrors, resetField, formState: {errors, isSubmitting}} =
    useForm<z.infer<typeof resetPassword>>({
      resolver: zodResolver(resetPassword),
      defaultValues: {email, password: '', confirmPassword: '', code: ''},
    })
  const address = useWatch({control, name: 'email'})
  const submit = handleSubmit(async ({email, code, password}) => {
    try {
      await operations.resetPassword({email, code, password})
      back(email)
    } catch (e) {
      setError('root', {message: e instanceof Error ? e.message : '无法重置密码，请稍后重试。'})
    }
  })
  return <Modal close={() => back()} title="找回密码" busy={isSubmitting}
    description={enabled ? '用注册邮箱验证身份。重置后，已登录的设备都需要重新登录。' : '当前未开放邮箱找回，请联系管理员。'}>
    {enabled && <form className="form-grid" onSubmit={submit} noValidate>
      <label className="field">邮箱地址
        <input {...register('email')} type="email" autoComplete="username" readOnly={isSubmitting}
          placeholder="you@example.com" aria-invalid={!!errors.email}/>
        {errors.email && <small role="alert">{errors.email.message}</small>}
      </label>
      <EmailCode purpose="reset" email={address} input={register('code')} error={errors.code?.message} disabled={isSubmitting}
        validateEmail={() => trigger('email', {shouldFocus: true})}
        onSent={() => {clearErrors('root'); resetField('code')}}/>
      <label className="field">新密码
        <input {...register('password')} type="password" autoComplete="new-password" readOnly={isSubmitting}
          placeholder="至少 8 个字符" aria-invalid={!!errors.password}/>
        {errors.password && <small role="alert">{errors.password.message}</small>}
      </label>
      <label className="field">确认新密码
        <input {...register('confirmPassword')} type="password" autoComplete="new-password" readOnly={isSubmitting}
          placeholder="再次输入新密码" aria-invalid={!!errors.confirmPassword}/>
        {errors.confirmPassword && <small role="alert">{errors.confirmPassword.message}</small>}
      </label>
      {errors.root && <Notice warn>{errors.root.message}</Notice>}
      <Button type="submit" loading={isSubmitting} size="lg">重置密码</Button>
    </form>}
    <Button className="mt-2 w-full" variant="plain" disabled={isSubmitting} onClick={() => back()}>返回登录</Button>
  </Modal>
}
