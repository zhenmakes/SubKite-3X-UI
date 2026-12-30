// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useId, useState } from 'react'
import { ChevronDown, RefreshCw, Search } from 'lucide-react'
import { PanelConflict, useAdminLines, usePanelInventory, type Panel, type User } from './api/admin'
import { dateTime } from './domain'
import { filterInventory, nodeName, nodeStatus, syncResult } from './inventory'
import { Button, Failure, Notice } from './ui'
import './inventory.css'

type SnapshotProps = {user: User; panel: Panel; reload: () => Promise<unknown>}

export function PanelResources({user, panel, reload, expanded, toggle, sync, syncing, busy}: SnapshotProps & {
  expanded: boolean; toggle: () => void; sync: () => void; syncing: boolean; busy: boolean
}) {
  const id = useId()
  const info = panel.inventory
  const success = info?.status === 'ready'
  return <div className="panel-resources">
    <div className="resource-summary">
      <div>
        <div className="resource-title">
          <h4>节点与入站</h4>
          {info ? <span role="status" className={'status ' + (success ? 'ok' : 'attention')}>
            <i/>{success ? '同步成功' : '同步失败'}
          </span> : <span>尚未同步</span>}
          {info?.syncedAt && <span>{info.nodeCount} 个远程节点 · {info.inboundCount} 个入站</span>}
        </div>
        <p>{info?.attemptedAt
          ? <>上次同步尝试 <time dateTime={info.attemptedAt}>{dateTime(info.attemptedAt, true)}</time></>
          : '同步只读取远端资源，不修改主控配置。'}</p>
      </div>
      <div className="resource-actions">
        {info?.syncedAt && <button type="button" className="text-link" aria-expanded={expanded}
          aria-controls={expanded ? id : undefined} onClick={toggle} disabled={syncing}>
          {expanded ? '收起资源' : '查看资源'}<ChevronDown size={14} aria-hidden/>
        </button>}
        <Button variant="outline" size="sm" disabled={!panel.enabled || busy} loading={syncing} onClick={sync}>
          {!syncing && <RefreshCw size={14} aria-hidden/>}{syncing ? '正在同步' : '同步资源'}
        </Button>
      </div>
    </div>
    {info && !success && <Notice warn>
      {syncResult(info.status)}。{info.syncedAt ? <>上次成功同步于 <time dateTime={info.syncedAt}>
        {dateTime(info.syncedAt, true)}</time>，保留的快照仅供查看。</> : '尚无可用快照。'}
      请检查主控配置并重新同步后再关联入站。
    </Notice>}
    {expanded && info?.syncedAt && <section id={id} aria-label="资源清单" className="resource-list">
      <Inventory key={panel.revision} user={user} panel={panel} reload={reload}/>
    </section>}
  </div>
}

function Inventory({user, panel, reload}: SnapshotProps) {
  const {data, error, refetch} = usePanelInventory(user, panel)
  const lines = useAdminLines(user)
  const [search, setSearch] = useState('')
  if (error) return <Failure error={error} retry={error instanceof PanelConflict ? reload : refetch}/>
  if (!data) return <p role="status">正在读取本地快照…</p>
  const {nodes, inbounds} = filterInventory(data, search, lines.data)
  const readOnly = !panel.enabled || panel.inventory?.status !== 'ready'
  return <>
    <div className="resource-tools">
      <span>{readOnly ? '历史快照 · 仅供查看' : '本地快照 · 关联请前往线路管理'}</span>
      <label><Search size={15} aria-hidden/>
        <input type="search" autoComplete="off" placeholder="搜索节点或入站" aria-label="搜索节点或入站"
          value={search} onChange={e => setSearch(e.target.value)}/>
      </label>
    </div>
    {lines.error && <Notice warn>线路占用情况加载失败。<button type="button" className="text-link" onClick={() => void lines.refetch()}>重试</button></Notice>}
    {!nodes.length && !inbounds.length ? <p role="status" className="resource-empty">
      {search.trim() ? '没有符合条件的资源' : '此主控暂无远程节点或入站'}
    </p> : <div className="resource-columns">
      <div>
        <h4>远程节点 <span>{nodes.length}</span></h4>
        {nodes.length ? <ul aria-label="远程节点">{nodes.map(node =>
          <li key={node.id}>
            <div><strong>{nodeName(node)}</strong>{node.name.trim() && <small>节点 #{node.id}</small>}</div>
            <span className={'status ' + (!node.enabled ? 'off' : node.status === 'online' ? 'ok' : 'attention')}>
              <i/>{nodeStatus(node)}
            </span>
          </li>)}</ul> : <p>暂无匹配的远程节点</p>}
      </div>
      <div>
        <h4>入站 <span>{inbounds.length}</span></h4>
        {inbounds.length ? <ul aria-label="入站">{inbounds.map(row =>
          <li key={row.id}>
            <div><strong>{row.name}</strong><small>{row.source}</small></div>
            <div className="resource-endpoint">{row.endpoint}
              <small>{readOnly ? '仅供查看' : row.reason || (lines.error ? '占用情况未知' : lines.data ? '可关联' : '查询占用中…')}</small>
            </div>
          </li>)}</ul> : <p>暂无匹配的入站</p>}
      </div>
    </div>}
  </>
}
