// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { MailCheck } from 'lucide-react'
import { operations, query, useNotificationPreferences, type Model, type User } from './api/customer'
import { emailCode } from './credentials'
import { EmailCode } from './email-code'
import { Button, Failure, Loader, Modal, Notice } from './ui'

type Input = Model['NotificationPreferencesInput']

const events = [
  ['expiry', '订阅到期', '提前 7、3、1 天'],
  ['usage', '流量用量', '已用 80%、90% 或耗尽'],
  ['ticket', '工单进度', '客服回复或关闭工单'],
  ['payment', '付款成功', '订单款项已入账'],
  ['delivery', '交付完成', '订阅已开通或续期'],
] as const
const channels = [['inbox', '站内信'], ['email', '邮件']] as const

function inputs({revision, expiry, usage, ticket, payment, delivery}: Input): Input {
  return {revision, expiry, usage, ticket, payment, delivery}
}

export function NotificationPreferences({user, close}: {user: User; close: (saved?: boolean) => void}) {
  const {data, error, isFetching, refetch} = useNotificationPreferences(user)
  const [draft, setDraft] = useState<Input>()
  const [sending, setSending] = useState(false)
  const {register, handleSubmit, resetField, setError, formState: {errors, isSubmitting}} =
    useForm<{code: string}>({defaultValues: {code: ''}})
  function refresh() { void refetch() }
  const save = useMutation({
    mutationFn: operations.saveNotificationPreferences,
    onSuccess: () => close(true),
    onError: refresh,
  })
  const busy = save.isPending || sending || isSubmitting
  const stale = !!data && !!draft && draft.revision !== data.revision
  const changed = data && draft && events.some(([event]) => channels.some(([key]) => data[event][key] !== draft[event][key]))
  const emailReady = data?.emailAvailable && data.emailVerified
  const blocked = data && draft && !emailReady && events.some(([event]) => draft[event].email && !data[event].email)
  const verify = handleSubmit(async ({code}) => {
    if (sending || save.isPending || isFetching) return
    try {
      const updated = await operations.verifyEmail(code)
      if (query.getQueryData<User>(['me'])?.id === user.id) {
        query.setQueryData(['notification-preferences', user.id], updated)
      }
    } catch (e) {
      setError('code', {message: e instanceof Error ? e.message : '验证失败，请重试。'}, {shouldFocus: true})
      refresh()
    }
  })
  return <Modal title="通知偏好" description="选择每类提醒的接收方式。账户安全和异常通知不受影响。"
    busy={busy} close={() => close()}>
    {!data && isFetching && <Loader/>}
    {error && <Failure error={error} retry={refetch}/>}
    {data && <div className="form-grid">
      <table className="preference-table" aria-label="提醒接收方式">
        <thead><tr>
          <th scope="col">提醒内容</th>
          {channels.map(([key, name]) => <th key={key} scope="col">{name}</th>)}
        </tr></thead>
        <tbody>{events.map(([event, title, detail]) => {
          const current = (draft ?? data)[event]
          return <tr key={event}>
            <th scope="row">{title}<small>{detail}</small></th>
            {channels.map(([key, name]) => <td key={key}>
              <button type="button" role="switch" aria-checked={current[key]} aria-label={title + ' · ' + name}
                disabled={busy || stale || (key === 'email' && !emailReady && !data[event].email && !current.email)}
                onClick={() => {
                  save.reset()
                  setDraft({...(draft ?? inputs(data)), [event]: {...current, [key]: !current[key]}})
                }}/>
            </td>)}
          </tr>
        })}</tbody>
      </table>
      {!data.emailAvailable ? <p className="subtext" role="status">
        邮件服务暂不可用。你仍可修改站内信设置，或关闭已开启的邮件提醒。
      </p> : data.emailVerified ? <p role="status" className="flex items-center gap-2 text-sm">
        <MailCheck size={17} className="ready" aria-hidden/><span className="wrap-anywhere">邮箱已验证 · {user.email}</span>
      </p> : <form className="grid min-w-0 gap-3" onSubmit={verify} noValidate>
        <p className="subtext">验证 {user.email} 后即可开启邮件提醒。</p>
        <EmailCode purpose="verify" email={user.email} onSending={setSending} onFailure={refresh}
          input={register('code', {validate: value => emailCode.safeParse(value).success || '请输入 6 位数字验证码'})}
          error={errors.code?.message} disabled={busy || isFetching} onSent={() => resetField('code')}/>
        <Button type="submit" variant="outline" disabled={busy || isFetching} loading={isSubmitting}>验证邮箱</Button>
      </form>}
      {stale ? <Notice warn>通知偏好已在其他页面更改。
        <button type="button" className="text-link" onClick={() => {setDraft(undefined); save.reset()}}>加载最新设置</button>
      </Notice> : save.error && <Failure error={save.error}/>}
      {blocked && <Notice warn>请先关闭本次新增的邮件提醒，再保存偏好。</Notice>}
      <div className="actions justify-end">
        <Button variant="plain" disabled={busy} onClick={() => close()}>取消</Button>
        <Button disabled={busy || isFetching || stale || !changed || blocked} loading={save.isPending}
          onClick={() => draft && save.mutate(draft)}>保存偏好</Button>
      </div>
    </div>}
  </Modal>
}
