// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useRef, useState, type ReactNode } from 'react'
import { ChevronLeft, ChevronRight, Search, SearchX } from 'lucide-react'
import { flexRender, getCoreRowModel, getFilteredRowModel, getPaginationRowModel, useReactTable, type ColumnDef } from '@tanstack/react-table'
import { Button } from './ui'

export function Records<T extends {id: string} | {code: string}>({rows, columns, placeholder, label, action}: {
  rows: T[]; columns: ColumnDef<T>[]; placeholder: string; label: string; action?: ReactNode
}) {
  const [search, setSearch] = useState('')
  const input = useRef<HTMLInputElement>(null)
  // This table consumes the mutable instance locally and is not memoized.
  // eslint-disable-next-line react-hooks/incompatible-library
  const table = useReactTable({
    data: rows, columns, getRowId: row => 'id' in row ? row.id : row.code,
    state: { globalFilter: search }, onGlobalFilterChange: setSearch,
    getCoreRowModel: getCoreRowModel(), getPaginationRowModel: getPaginationRowModel(),
    getFilteredRowModel: getFilteredRowModel(),
  })
  const count = table.getFilteredRowModel().rows.length
  return <div className="surface records">
    <div className="table-tools">
      <label>
        <Search size={15} aria-hidden/>
        <input ref={input} type="search" aria-label={placeholder} value={search} onChange={e => setSearch(e.target.value)} placeholder={placeholder}/>
      </label>
      <span role="status">共 {count} 条</span>{action}
    </div>
    <table aria-label={label}>
      <thead>{table.getHeaderGroups().map(group => <tr key={group.id}>
        {group.headers.map(h => <th key={h.id} scope="col">{flexRender(h.column.columnDef.header, h.getContext())}</th>)}
      </tr>)}</thead>
      <tbody>{table.getRowModel().rows.map(row => <tr key={row.id}>
        {row.getVisibleCells().map(c => <td key={c.id} data-col={c.column.id} data-label={String(c.column.columnDef.header)}>
          {flexRender(c.column.columnDef.cell, c.getContext())}
        </td>)}
      </tr>)}</tbody>
    </table>
    {!count && <div className="record-empty">
      <SearchX size={20} aria-hidden/>
      <p>{search ? '没有匹配的记录' : '暂无记录'}</p>
      {search && <button className="text-link" onClick={() => { setSearch(''); input.current?.focus() }}>清空搜索</button>}
    </div>}
    {table.getPageCount() > 1 && <nav className="pagination" aria-label={`${label}分页`}>
      <Button size="sm" variant="outline" disabled={!table.getCanPreviousPage()} onClick={() => table.previousPage()} aria-label="上一页"><ChevronLeft size={15}/></Button>
      <span aria-live="polite">第 {table.getState().pagination.pageIndex + 1} 页，共 {table.getPageCount()} 页</span>
      <Button size="sm" variant="outline" disabled={!table.getCanNextPage()} onClick={() => table.nextPage()} aria-label="下一页"><ChevronRight size={15}/></Button>
    </nav>}
  </div>
}

export function RecordItem({name, kind, id}: {name: string; kind?: string; id: string}) {
  return <>
    <div className="record-title">{name}{kind && <span className="dimmed"> · {kind}</span>}</div>
    <span className="mono">{id}</span>
  </>
}
