// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useState } from 'react'
import { Check, Clipboard, KeyRound, Link2Off, LockKeyhole } from 'lucide-react'
import { LinkConflict, operations, refresh, WrongPassword, type Subscription } from './api/customer'
import { accessAllowed, fullLink, waitingForPanel } from './domain'
import { Button, Failure, Modal, Notice } from './ui'

type Target = {sub: Subscription; revoke: boolean}

function issueLabel(sub: Subscription) {
  return sub.hasLink ? '重置订阅链接' : '获取订阅链接'
}

export function SubscriptionLinks({sub}: {sub: Subscription}) {
  // Keep the revision the user saw, even if a refetch replaces the card.
  const [target, setTarget] = useState<Target>()
  return <>
    {sub.hasLink && <Button variant="outline" className="revoke-link" onClick={() => setTarget({sub, revoke: true})}>
      <Link2Off size={15} aria-hidden/>撤销订阅链接
    </Button>}
    {accessAllowed(sub.status) && !waitingForPanel(sub) && <Button onClick={() => setTarget({sub, revoke: false})}>
      <KeyRound size={15} aria-hidden/>{issueLabel(sub)}
    </Button>}
    {target && <LinkDialog {...target} close={() => setTarget(undefined)}/>}
  </>
}

function LinkDialog({sub, revoke, close}: Target & {close: () => void}) {
  // Password and one-time download address stay local to this open dialog.
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<Error>()
  const [url, setUrl] = useState('')
  const [revoked, setRevoked] = useState(false)
  const conflict = error instanceof LinkConflict || !sub.linkRevision
  const text = revoke ? '撤销订阅链接' : issueLabel(sub)
  const title = revoked ? '订阅链接已撤销' : url ? '订阅链接已生成' : text

  async function submit() {
    if (busy || !password || conflict) return
    setBusy(true)
    setError(undefined)
    setPassword('')
    try {
      if (revoke) {
        await operations.revokeLink(sub.id, password, sub.linkRevision)
        setRevoked(true)
      } else {
        const result = await operations.link(sub.id, password, sub.linkRevision)
        setUrl(fullLink(result.url, window.location.origin))
      }
    } catch (reason) {
      setError(reason instanceof Error ? reason : new Error('操作未完成，请稍后重试。'))
    } finally {
      setBusy(false)
      void refresh()
    }
  }

  return <Modal title={title} close={close} busy={busy} description={sub.planName + ' · ' + sub.id}>
    {revoked ? <div className="grid gap-5">
      <Notice>原链接已失效，订阅权益保留，未生成新链接。</Notice>
      <Button onClick={close}>完成</Button>
    </div> : url ? <DownloadLink url={url} xuiDelivery={sub.xuiDelivery}/> : conflict ? <div className="grid gap-5">
      <Notice warn>订阅链接状态已变更，请返回「我的订阅」核对最新状态后再操作。</Notice>
      <Button onClick={close}>返回我的订阅</Button>
    </div> : <form className="form-grid" onSubmit={e => { e.preventDefault(); void submit() }}>
      <Notice warn={sub.hasLink}>{revoke
        ? '撤销后，历史链接立即失效，无法继续下载或刷新。订阅权益保留，不生成新链接。设备上已下载的配置不会自动删除。'
        : sub.hasLink ? '旧地址将立即失效，所有设备都需更新订阅链接。重置不会撤销已经下载的连接配置。'
          : '链接只在生成后显示一次，请妥善保管。'}</Notice>
      {sub.xuiDelivery && <Notice warn>{revoke ? '撤销下载链接不会停用真实客户端。'
        : <>链接可下载真实客户端配置，默认格式为 Mihomo。{!sub.autoDelivery && '仅限本人测试，'}请勿转发。</>}</Notice>}
      <label className="field">验证登录密码
        <input type="password" autoComplete="current-password" value={password} required disabled={busy}
          aria-invalid={error instanceof WrongPassword} placeholder="请输入账号密码"
          onChange={e => { setError(undefined); setPassword(e.target.value) }}/>
      </label>
      {error instanceof WrongPassword ? <Notice warn>登录密码不正确，请重新输入。</Notice> : error && <Failure error={error}/>}
      {revoke ? <div className="grid grid-cols-2 gap-3">
        <Button size="lg" variant="outline" onClick={close} disabled={busy}>取消</Button>
        <Button type="submit" size="lg" variant="danger" loading={busy} disabled={!password}>确认撤销</Button>
      </div> : <Button type="submit" size="lg" loading={busy} disabled={!password}><LockKeyhole size={16}/>{text}</Button>}
    </form>}
  </Modal>
}

function DownloadLink({url, xuiDelivery}: {url: string; xuiDelivery?: boolean}) {
  if (!xuiDelivery) return <>
    <Notice>链接只在本次显示，请立即复制并妥善保管。所有线路均为模拟选项，实际流量直连，不提供真实代理。</Notice>
    <CopyLink url={url}/>
  </>
  const universal = new URL(url)
  universal.searchParams.set('format', 'base64')
  return <div className="grid grid-cols-1 gap-4">
    <Notice warn>两种链接均可下载真实客户端配置，共用同一订阅凭据。链接仅在本次显示，重置或撤销将使两种链接同时失效。</Notice>
    <CopyLink url={url} format="Mihomo" label="Mihomo（默认）"/>
    <CopyLink url={universal.href} format="通用" label="通用（Base64）"/>
  </div>
}

function CopyLink({url, format, label}: {url: string; format?: string; label?: string}) {
  const [copied, setCopied] = useState<boolean>()
  async function copy() {
    try {
      await navigator.clipboard.writeText(url)
      setCopied(true)
    } catch { setCopied(false) }
  }
  const name = format === 'Mihomo' ? ' Mihomo ' : format ?? ''
  return <div className={format ? 'grid grid-cols-1 gap-2' : 'mt-4 grid grid-cols-1 gap-4'}>
    {label && <strong className="text-sm">{label}</strong>}
    <input className="mono min-w-0" readOnly aria-label={(format || '') + '订阅链接'} value={url} onFocus={e => e.currentTarget.select()}/>
    {copied === false && <Notice warn>无法访问剪贴板，请选中链接后手动复制。</Notice>}
    <Button className="w-full" size="lg" onClick={copy} variant={format === '通用' ? 'outline' : 'primary'} aria-live="polite">
      {copied ? <Check size={17}/> : <Clipboard size={17}/>}
      {copied ? '已复制' : '复制'}{name}链接
    </Button>
  </div>
}
