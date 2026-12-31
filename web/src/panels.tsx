// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import type { z } from 'zod'
import { Activity, Check, Clock3, Copy, LockKeyhole, Pencil, Plus, Server, Trash2 } from 'lucide-react'
import {
  operations, PanelConflict, query, useAdminPanels,
  type Panel, type PanelInput, type PanelSnapshot, type User,
} from './api/admin'
import { dateTime } from './domain'
import { panelInput } from './panel-input'
import { PanelResources } from './panel-inventory'
import { Button, Failure, Loader, Modal, Notice } from './ui'
import './panels.css'

type Action = {kind: 'create'; panel?: never} | {kind: 'edit' | 'toggle' | 'remove'; panel: Panel}
type Commit = (record: Panel, kind?: 'create' | 'remove') => Promise<void>

export function ManagePanels({user}: {user: User}) {
  const {data, error, refetch} = useAdminPanels(user)
  const [action, setAction] = useState<Action>()
  if (!data) return error ? <Failure error={error} retry={refetch}/> : <Loader/>

  const commit: Commit = async (record, kind) => {
    const queryKey = ['admin', user.id, 'panels']
    await query.cancelQueries({queryKey})
    if (query.getQueryData<User>(['me'])?.id !== user.id) return
    query.setQueryData<Panel[]>(queryKey, list => {
      if (!list) return list
      if (kind === 'remove') return list.filter(item => item.id !== record.id)
      if (!list.some(item => item.id === record.id)) return kind === 'create' ? [record, ...list] : list
      return list.map(item => item.id === record.id && item.revision <= record.revision ? record : item)
    })
    void query.invalidateQueries({queryKey: ['admin', user.id, 'audit']})
  }
  const add = <Button onClick={() => setAction({kind: 'create'})}><Plus size={16}/>添加面板</Button>
  return <div className="panel-list">
    {error && <Failure error={error} retry={refetch}/>}
    {data.length ? <>
      <div className="panel-toolbar">
        <div>
          <h2>3X-UI 主控 <span>{data.length}</span></h2>
          <p>自动交付需将面板 ID 配置为 <code>SUBKITE_XUI_DELIVERY_PANEL_ID</code>，再在套餐中开启。测试环境可单独使用 <code>SUBKITE_XUI_TEST_PANEL_ID</code>，赠送时逐单确认。两种模式互斥。</p>
        </div>
        {add}
      </div>
      {data.map(panel => <PanelCard key={user.id + '-' + panel.id} user={user} panel={panel}
        open={setAction} commit={commit} reload={refetch}/>)}
    </> : <section className="surface empty panel-empty">
      <span className="empty-icon"><Server size={23} aria-hidden/></span>
      <h2>添加首个 3X-UI 面板</h2>
      <p>使用主控地址和 API 令牌，手动测试连接、同步节点与入站。<br/>添加面板不会启用自动交付。</p>
      {add}
    </section>}
    {action && <PanelDialog action={action} close={() => setAction(undefined)} commit={commit} reload={refetch}/>}
  </div>
}

const failures = {
  denied: '认证失败，请检查 API 令牌和访问权限。',
  timeout: '连接超时，请稍后重试。',
  tls: '证书校验失败，请检查域名和证书链。',
  blocked: '地址受限，请使用公网 HTTPS 地址。',
  unreachable: '无法连接，请检查主机地址、端口和网络。',
  invalid: '响应格式不符，请检查管理路径和面板版本。',
  key_error: '凭据无法解密，请重新填写完整地址和令牌。',
}

function PanelCard({user, panel, open, commit, reload}: {
  user: User; panel: Panel; open: (action: Action) => void; commit: Commit; reload: () => Promise<unknown>
}) {
  const [pending, setPending] = useState<'check' | 'sync'>()
  const [expanded, setExpanded] = useState(false)
  const [error, setError] = useState<Error>()
  const busy = !!pending || error instanceof PanelConflict
  const checking = pending === 'check'
  const unchecked = panel.checkStatus === 'unchecked'
  const online = panel.checkStatus === 'online'
  const status = !panel.enabled ? '已停用' : unchecked ? '未测试' : online ? '连接正常' : '检查失败'
  const tone = !panel.enabled || unchecked ? 'off' : online ? 'ok' : 'attention'
  const request = async (kind: 'check' | 'sync') => {
    if (busy || !panel.enabled) return
    setPending(kind)
    if (kind === 'sync') setExpanded(false)
    setError(undefined)
    try {
      const perform = kind === 'sync' ? operations.syncPanel : operations.checkPanel
      const record = await perform(panel.id, panel.revision)
      if (record.id !== panel.id) throw new PanelConflict('主控信息不一致，请重新载入。')
      await commit(record)
      if (kind === 'sync' && record.inventory?.status === 'ready') setExpanded(true)
    } catch (err) {
      setError(err instanceof Error ? err : new Error('操作未完成，请重试。'))
    } finally {
      setPending(undefined)
    }
  }
  return <article className="surface panel-card" aria-label={panel.name}>
    <header>
      <div className="panel-identity">
        <span className="empty-icon"><Server size={20} aria-hidden/></span>
        <div>
          <div className="panel-name">
            <h3>{panel.name}</h3>
            {panel.autoDelivery && <span className="status working">自动交付主控</span>}
            <span className={'status ' + tone} role="status"><i/>{status}</span>
          </div>
          <div className="panel-address">
            <span className="mono">{panel.origin}</span>
            {panel.hasBasePath && <span><LockKeyhole size={12} aria-hidden/>自定义路径</span>}
          </div>
        </div>
      </div>
      <div className="actions">
        <Button variant="outline" size="sm" disabled={!panel.enabled || busy} loading={checking} onClick={() => request('check')}>
          {!checking && <Activity size={15}/>}{checking ? '正在测试' : '测试连接'}
        </Button>
        <Button variant="plain" size="sm" disabled={busy} onClick={() => open({kind: 'edit', panel})}>
          <Pencil size={14}/>编辑
        </Button>
        <Button variant="plain" size="sm" disabled={busy} onClick={() => open({kind: 'toggle', panel})}>
          {panel.enabled ? '停用' : '启用'}
        </Button>
        <Button variant="plain" size="sm" disabled={busy} onClick={() => open({kind: 'remove', panel})}
          aria-label="移除面板" title="移除面板" className="panel-remove"><Trash2 size={15}/></Button>
      </div>
    </header>
    {error && <Notice warn>{error.message} {error instanceof PanelConflict &&
      <button className="text-link" onClick={async () => { await reload(); setError(undefined) }}>重新载入</button>}
    </Notice>}
    {panel.enabled && panel.checkStatus !== 'unchecked' && panel.checkStatus !== 'online' &&
      <Notice warn>{failures[panel.checkStatus] ?? '未能读取状态，请检查面板配置。'}</Notice>}
    {panel.enabled && online && panel.snapshot && <Snapshot data={panel.snapshot}/>}
    <PanelResources user={user} panel={panel} expanded={expanded} toggle={() => setExpanded(!expanded)}
      reload={reload} sync={() => request('sync')} syncing={pending === 'sync'} busy={busy}/>
    <footer><Clock3 size={13} aria-hidden/>
      {panel.checkedAt ? <>上次测试 <time dateTime={panel.checkedAt}>{dateTime(panel.checkedAt)}</time>
        {panel.latencyMs >= 0 && <span>· {panel.latencyMs} ms</span>}</>
        : panel.enabled ? '尚未测试连接' : '启用后可测试连接'}
      <PanelID id={panel.id}/>
    </footer>
  </article>
}

function PanelID({id}: {id: string}) {
  const [copied, setCopied] = useState<boolean>()
  async function copy() {
    try {
      await navigator.clipboard.writeText(id)
      setCopied(true)
    } catch { setCopied(false) }
  }
  return <>
    <button type="button" className="help-link ml-auto min-h-7" onClick={copy} aria-live="polite">
      {copied ? <><Check size={14} aria-hidden/>已复制面板 ID</> : <><Copy size={14} aria-hidden/>复制面板 ID</>}
    </button>
    {copied === false && <label className="w-full" role="alert">无法使用剪贴板，请手动复制面板 ID
      <input className="mono mt-1" readOnly value={id} aria-label="面板 ID" onFocus={e => e.currentTarget.select()}/>
    </label>}
  </>
}

const xray = {running: '运行中', stopped: '已停止', error: '异常', unknown: '未知'}
function uptime(seconds: number) {
  if (seconds < 0) return '—'
  const hours = Math.floor(seconds / 3600)
  if (hours >= 24) return Math.floor(hours / 24) + ' 天 ' + hours % 24 + ' 小时'
  if (seconds < 60) return seconds + ' 秒'
  return (hours ? hours + ' 小时 ' : '') + Math.floor(seconds % 3600 / 60) + ' 分'
}

function Load({percent}: {percent: number}) {
  if (percent < 0) return <>—</>
  return <><progress max={100} value={percent} aria-hidden/>{Number(percent.toFixed(1))}%</>
}

function Snapshot({data}: {data: PanelSnapshot}) {
  return <dl className="panel-metrics">
    <div><dt>面板版本</dt><dd>{data.panelVersion || '—'}</dd></div>
    <div><dt>Xray</dt><dd className={data.xrayState === 'running' ? 'ready' : ''}>
      {xray[data.xrayState]} {data.xrayVersion}</dd></div>
    <div><dt>运行时间</dt><dd>{uptime(data.uptimeSeconds)}</dd></div>
    <div><dt>CPU</dt><dd><Load percent={data.cpuPercent}/></dd></div>
    <div><dt>内存</dt><dd><Load percent={data.memoryPercent}/></dd></div>
  </dl>
}

function PanelDialog({action: {kind, panel}, close, commit, reload}: {
  action: Action; close: () => void; commit: Commit; reload: () => Promise<unknown>
}) {
  const remove = kind === 'remove', toggle = kind === 'toggle'
  const title = remove ? '移除面板' : toggle ? (panel?.enabled ? '停用面板' : '启用面板') : panel ? '编辑面板' : '添加面板'
  const description = remove || toggle ? panel!.name + ' · ' + panel!.origin
    : panel ? '原地址和令牌留空保留。已绑定客户端时不可更换地址。更新令牌后请重新同步资源。'
    : '保存后可手动测试连接或同步资源。只读同步无需写入权限，请按用途授予最小权限。'
  const [conflict, setConflict] = useState(false)
  const schema = panelInput(panel?.revision ?? 0)
  const {register, handleSubmit, setError, formState: {errors, isSubmitting}} =
    useForm<z.input<typeof schema>, unknown, PanelInput>({
      resolver: zodResolver(schema),
      defaultValues: {
        name: panel?.name ?? '', baseUrl: '', token: '', reason: '',
        enabled: toggle ? !panel?.enabled : panel?.enabled ?? true,
      },
    })
  // Avoid storing write-only credentials in the mutation cache.
  const submit = handleSubmit(async body => {
    if (conflict) return
    try {
      if (kind === 'remove') {
        await operations.removePanel(panel.id, panel.revision, body.reason)
        await commit(panel, 'remove')
      } else {
        if (panel) await commit(await operations.updatePanel(panel.id, body))
        else await commit(await operations.createPanel(body), 'create')
      }
      close()
    } catch (err) {
      if (err instanceof PanelConflict) setConflict(true)
      setError('root', {message: err instanceof Error ? err.message : '操作未完成，请重试。'})
    }
  })
  return <Modal title={title} close={close} description={description} busy={isSubmitting}>
    <form className="form-grid panel-form" onSubmit={submit} noValidate autoComplete="off">
      {remove ? <Notice warn>仅删除本站保存的面板配置和凭据。仍关联线路或客户端时无法移除。</Notice>
        : toggle ? <Notice>停用后不可测试连接、同步资源或新增入站关联。原有关联保留。已绑定客户端的主控无法停用。</Notice>
        : <>
          <div className="field">
            <label htmlFor="panel-name">面板名称</label>
            <input id="panel-name" {...register('name')} placeholder="填写易于识别的名称" aria-invalid={!!errors.name}/>
            {errors.name && <small role="alert">{errors.name.message}</small>}
          </div>
          <div className="field">
            <label htmlFor="panel-url">面板地址</label>
            <input id="panel-url" {...register('baseUrl')} type="text" inputMode="url" autoComplete="off"
              placeholder={panel ? panel.origin + (panel.hasBasePath ? ' · 自定义路径已隐藏' : '') : 'https://panel.example.org/admin/'}
              spellCheck={false} aria-invalid={!!errors.baseUrl} aria-describedby="panel-url-help"/>
            {errors.baseUrl && <small role="alert">{errors.baseUrl.message}</small>}
            <p id="panel-url-help">使用公网 HTTPS 地址，可包含管理路径。无需填写 /panel/api。</p>
          </div>
          <div className="field">
            <label htmlFor="panel-token">API 令牌</label>
            <input id="panel-token" {...register('token')} type="password" autoComplete="new-password"
              placeholder={panel ? '已设置，留空保留' : '只粘贴令牌，无需 Bearer 前缀'} aria-invalid={!!errors.token}/>
            {errors.token && <small role="alert">{errors.token.message}</small>}
          </div>
          <label className="settings-switch">启用主控
            <input type="checkbox" role="switch" {...register('enabled')}/>
          </label>
        </>}
      <div className="field">
        <label htmlFor="panel-reason">操作原因</label>
        <input id="panel-reason" {...register('reason')} placeholder="请填写 2 至 300 字，勿含凭据或管理路径"
          aria-invalid={!!errors.reason}/>
        {errors.reason && <small role="alert">{errors.reason.message}</small>}
      </div>
      {errors.root && <Notice warn>{errors.root.message} {conflict &&
        <button type="button" className="text-link" onClick={async () => { await reload(); close() }}>重新载入列表</button>}
      </Notice>}
      <div className="actions justify-end">
        <Button disabled={isSubmitting} variant="outline" onClick={close}>取消</Button>
        <Button disabled={conflict} type="submit" variant={remove ? 'danger' : 'primary'} loading={isSubmitting}>
          {remove || toggle ? '确认' + title : panel ? '保存修改' : '保存面板'}
        </Button>
      </div>
    </form>
  </Modal>
}
