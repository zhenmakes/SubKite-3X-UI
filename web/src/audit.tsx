// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useEffect, useRef, useState } from 'react'
import { ChevronLeft, ChevronRight, RotateCcw, Search, SearchX } from 'lucide-react'
import { useAuditSearch, type AuditEntry, type User } from './api/client'
import { actionNames, auditDetail, auditInput, emptyFilters, type AuditFilters } from './audit-input'
import { dateTime } from './domain'
import { RecordItem } from './records'
import { Button, Failure, Loader, Notice } from './ui'
import './audit.css'

function AuditTable({rows}: {rows: AuditEntry[]}) {
  return <table aria-label="审计日志">
    <thead><tr>
      {['操作 / 对象编号', '操作人', '时间', '操作原因或详情'].map(name => <th key={name} scope="col">{name}</th>)}
    </tr></thead>
    <tbody>{rows.map(entry => <tr key={entry.id}>
      <td data-col="item"><RecordItem name={actionNames[entry.action] ?? entry.action} id={entry.subject}/></td>
      <td data-label="操作人">{entry.actor || '系统'}</td>
      <td data-label="时间"><time dateTime={entry.createdAt}>{dateTime(entry.createdAt, true)}</time></td>
      <td data-label="操作原因或详情">{auditDetail(entry)}</td>
    </tr>)}</tbody>
  </table>
}

export function AuditLog({user}: {user: User}) {
  const [draft, setDraft] = useState(emptyFilters)
  const [filters, setFilters] = useState(emptyFilters)
  const [cursors, setCursors] = useState<string[]>([])
  const search = useRef<HTMLInputElement>(null)
  const results = useRef<HTMLDivElement>(null)
  const pending = draft !== filters
  const {body, error} = auditInput(draft, cursors.at(-1))
  const list = useAuditSearch(user, pending ? undefined : body)
  const busy = !error && (pending || list.isFetching)
  const next = list.data?.nextBefore
  const count = list.data?.items.length

  useEffect(() => {
    if (!pending) return
    const timeout = window.setTimeout(() => {
      setFilters(draft)
      setCursors([])
    }, 280)
    return () => window.clearTimeout(timeout)
  }, [draft, pending])

  function edit(field: keyof AuditFilters, value: string) {
    setDraft({...draft, [field]: value})
  }
  function reset() {
    setDraft(emptyFilters)
    setFilters(emptyFilters)
    setCursors([])
    search.current?.focus()
  }
  function changePage(trail: string[]) {
    setCursors(trail)
    results.current?.focus()
  }

  if (user.role !== 'admin') return <Notice warn>此页面仅限管理员使用。</Notice>
  return <div className="audit-log">
    <div className="surface records">
      <form aria-label="审计筛选" className="audit-filters" autoComplete="off" onSubmit={e => {
        e.preventDefault()
        if (error) return
        if (pending) {
          setFilters(draft)
          setCursors([])
        } else if (!list.isFetching) void list.refetch()
      }}>
        <label className="audit-keyword">关键词
          <span><Search size={15} aria-hidden/>
            <input ref={search} type="search" placeholder="操作码、邮箱、编号或详情" value={draft.query}
              onChange={e => edit('query', e.target.value)}/>
          </span>
        </label>
        <label>操作类型
          <select value={draft.action} onChange={e => edit('action', e.target.value)}>
            <option value="">全部操作</option>
            {Object.entries(actionNames).map(([key, name]) => <option key={key} value={key}>{name}</option>)}
          </select>
        </label>
        <label>对象编号
          <input placeholder="输入完整编号" value={draft.subject} onChange={e => edit('subject', e.target.value)}/>
        </label>
        <label>开始日期
          <input type="date" value={draft.start} onChange={e => edit('start', e.target.value)}/>
        </label>
        <label>结束日期
          <input type="date" value={draft.end} onChange={e => edit('end', e.target.value)}/>
        </label>
        <div className="audit-tools">
          <span>按本地时间，含结束日</span>
          <button className="help-link" type="button" onClick={reset}><RotateCcw size={14} aria-hidden/>重置</button>
          <Button type="submit" variant="outline" size="sm" disabled={!!error || (!pending && list.isFetching)}>查询</Button>
        </div>
      </form>
      <div ref={results} tabIndex={-1} className="audit-results" aria-label="审计查询结果" role="region" aria-busy={busy}>
        {error ? <Notice warn>{error}</Notice>
          : busy || list.isPending ? <Loader/>
            : list.error ? <Failure error={list.error} retry={list.refetch}/>
              : count ? <AuditTable rows={list.data.items}/>
                : <div className="record-empty">
                  <SearchX size={20} aria-hidden/>
                  <p>{Object.keys(body ?? {}).length ? '没有符合条件的记录' : '暂无操作记录'}</p>
                </div>}
        {!error && <nav className="pagination" aria-label="审计日志分页">
          <Button size="sm" variant="outline" aria-label="上一页" disabled={busy || !cursors.length}
            onClick={() => changePage(cursors.slice(0, -1))}><ChevronLeft size={15}/></Button>
          <span aria-live="polite">第 {pending ? 1 : cursors.length + 1} 页{!busy && count !== undefined && ' · 本页 ' + count + ' 条'}</span>
          <Button size="sm" variant="outline" aria-label="下一页" disabled={busy || !next || !!list.error}
            onClick={() => next && changePage([...cursors, next])}><ChevronRight size={15}/></Button>
        </nav>}
      </div>
    </div>
  </div>
}
