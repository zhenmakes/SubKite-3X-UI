// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import type { ColumnDef } from '@tanstack/react-table'
import { ChevronDown, Plus, Route, Trash2 } from 'lucide-react'
import { useForm, useWatch } from 'react-hook-form'
import type { z } from 'zod'
import {
  LineConflict, operations, PanelConflict, refresh, useAdminLines, useAdminPanels, useAdminPlans, usePanelInventory,
  type AdminLine, type LineInput, type User,
} from './api/admin'
import { lineInput } from './line-input'
import { inventoryRows, mappingRevision, panelAvailable } from './inventory'
import { Records, RecordItem } from './records'
import { Button, Failure, Loader, Modal, Notice } from './ui'

type Action = {kind: 'create'; line?: never} | {kind: 'edit' | 'toggle' | 'remove'; line: AdminLine}

function PlanReferences({line, user}: {line: AdminLine; user: User}) {
  const {data, error, refetch} = useAdminPlans(user)
  if (error) return <Failure error={error} retry={refetch}/>
  if (!data) return <span className="dimmed" role="status">正在加载…</span>
  const plans = data.filter(plan => plan.lineCodes.includes(line.code))
  return plans.length ? <ul>
    {plans.map(plan => <li key={plan.id}>{plan.name} <span className="dimmed">· {plan.active ? '已上架' : '已下架'}</span></li>)}
  </ul> : <span className="dimmed">引用已变更，请刷新列表</span>
}

function References({line, user}: {line: AdminLine; user: User}) {
  const [open, setOpen] = useState(false)
  if (!line.planCount) return <span className="dimmed">未引用</span>
  return <details className="line-references" onToggle={event => setOpen(event.currentTarget.open)}>
    <summary>{line.planCount} 个套餐 · {line.activePlanCount} 在售 <ChevronDown size={13} aria-hidden/></summary>
    {open && <PlanReferences user={user} line={line}/>}
  </details>
}

export function ManageLines({user}: {user: User}) {
  const {data, error, refetch} = useAdminLines(user)
  const [action, setAction] = useState<Action>()
  if (!data) return error ? <Failure error={error} retry={refetch}/> : <Loader/>

  const columns: ColumnDef<AdminLine>[] = [
    {header: '线路 / 代码', id: 'item', accessorFn: l => l.name + ' ' + l.code,
      cell: ({row: {original: l}}) => <RecordItem name={l.name} id={l.code}/>},
    {header: '主控 / 入站', accessorFn: l => l.panelId ? l.panelName + ' · #' + l.inboundId + (l.autoDelivery ? ' · 可自动交付' : '') : '纯模拟'},
    {header: '套餐引用', id: 'references',
      cell: ({row}) => <References user={user} line={row.original}/>},
    {header: '状态', id: 'status', accessorFn: l => l.enabled ? '已启用' : '已停用',
      cell: ({row: {original: l}}) => l.enabled
        ? <span className="status ok"><i/>已启用</span>
        : <span className="status off"><i/>已停用</span>},
    {header: '操作', id: 'actions', cell: ({row: {original: line}}) => <div className="actions justify-end">
      <button className="text-link" onClick={() => setAction({kind: 'edit', line})}>编辑</button>
      <button className="text-link" disabled={line.enabled && line.activePlanCount > 0}
        title={line.activePlanCount ? '请先从在售套餐中移除此线路' : undefined}
        onClick={() => setAction({kind: 'toggle', line})}>{line.enabled ? '停用' : '启用'}</button>
      <button className="line-remove" disabled={line.planCount > 0} aria-label="移除线路"
        title={line.planCount ? '请先解除所有套餐引用' : '移除线路'} onClick={() => setAction({kind: 'remove', line})}>
        <Trash2 size={15} aria-hidden/>
      </button>
    </div>},
  ]
  const create = <Button size="sm" onClick={() => setAction({kind: 'create'})}><Plus size={15}/>新建线路</Button>
  return <div className="line-catalog">
    {error && <Failure error={error} retry={refetch}/>}
    {data.length ? <>
      <p>自动交付要求套餐全部线路关联同一指定主控上已同步并启用的 VLESS 入站。在售套餐使用的线路不能停用，解除全部套餐引用后才能移除。</p>
      <Records rows={data} columns={columns} placeholder="搜索线路、代码或主控" label="线路管理" action={create}/>
    </> : <section className="surface empty account-empty">
      <span className="empty-icon"><Route size={21} aria-hidden/></span>
      <h2>新建首条线路</h2>
      <p>启用后即可在套餐中选择。需在套餐中单独开启自动交付。</p>
      {create}
    </section>}
    {action && <LineDialog user={user} action={action} lines={data} close={() => setAction(undefined)}/>}
  </div>
}

function LineDialog({user, action: {kind, line}, lines, close}: {
  user: User; action: Action; lines: AdminLine[]; close: () => void
}) {
  const remove = kind === 'remove', toggle = kind === 'toggle'
  const title = remove ? '移除线路' : toggle ? (line?.enabled ? '停用线路' : '启用线路') : line ? '编辑线路' : '新建线路'
  const description = remove || toggle ? line!.name + ' · ' + line!.code
    : '可选关联 3X-UI 主控和入站。保存时不访问远端，默认模拟交付。'
  const panels = useAdminPanels(user, !remove && !toggle)
  const [conflict, setConflict] = useState(false)
  const schema = lineInput(remove || toggle ? [] : lines, line)
  const {register, handleSubmit, control, setValue, setError, clearErrors, formState: {errors, isSubmitting}} =
    useForm<z.input<typeof schema>, unknown, LineInput>({
      resolver: zodResolver(schema),
      defaultValues: {
        code: line?.code ?? '', name: line?.name ?? '', reason: '',
        enabled: toggle ? !line?.enabled : line?.enabled ?? true,
        panelId: line?.panelId ?? '', inboundId: line?.inboundId ? String(line.inboundId) : '',
      },
    })
  const panelId = useWatch({control, name: 'panelId'})
  const inboundId = useWatch({control, name: 'inboundId'})
  const [selectedRevision, setSelectedRevision] = useState<number>()
  const panel = !toggle && !remove ? panels.data?.find(item => item.id === panelId) : undefined
  const available = panel && panelAvailable(panel)
  const manual = available && !panel.inventory
  const snapshot = usePanelInventory(user, available && !manual ? panel : undefined)
  const inventory = snapshot.isSuccess && !snapshot.isFetching ? snapshot.data : undefined
  const choices = inventory ? inventoryRows(inventory, lines, line) : []
  const selected = choices.find(row => row.id === Number(inboundId))
  const binding = mappingRevision({panelId, inboundId: Number(inboundId), selectedRevision, saved: line, lines, inventory,
    panel: panels.error || panels.isFetching ? undefined : panel})
  const submit = handleSubmit(async body => {
    if (conflict || binding.blocked) return
    if (binding.panelRevision !== undefined) body.panelRevision = binding.panelRevision
    try {
      if (kind === 'remove') await operations.removeLine(line.code, line.revision, body.reason)
      else if (line) await operations.updateLine(line.code, body)
      else await operations.createLine(body)
      await refresh()
      close()
    } catch (error) {
      if (error instanceof LineConflict || error instanceof PanelConflict) setConflict(true)
      setError('root', {message: error instanceof Error ? error.message : '操作未完成，请重试。'})
    }
  })
  return <Modal title={title} description={description} busy={isSubmitting} close={close}>
    <form className="form-grid line-form" onSubmit={submit} noValidate autoComplete="off">
      {remove ? <Notice warn>确认移除这条线路？移除后无法撤销。已有订单和订阅保留原线路，远端主控不受影响。</Notice>
        : toggle ? <Notice>{line?.enabled ? '停用后，新套餐无法选择这条线路，已有订单和订阅不受影响。' : '启用后即可在套餐中选择这条线路。'}</Notice>
        : <>
          <div className="field">
            <label htmlFor="line-code">线路代码</label>
            <input id="line-code" className="mono" {...register('code')} readOnly={!!line} spellCheck={false}
              placeholder="例如 EDGE_01" aria-invalid={!!errors.code} aria-describedby="line-code-help"/>
            <p id="line-code-help">大写字母开头，可含数字、短横线和下划线，创建后不可更改。</p>
            {errors.code && <small role="alert">{errors.code.message}</small>}
          </div>
          <div className="field">
            <label htmlFor="line-name">线路名称</label>
            <input id="line-name" {...register('name')} aria-invalid={!!errors.name} placeholder="用户可见的名称，最多 48 字"/>
            {errors.name && <small role="alert">{errors.name.message}</small>}
          </div>
          <div className={'line-mapping' + (panelId && !manual ? ' inventory-mapping' : '')}>
            <div className="field">
              <label htmlFor="line-panel">关联主控</label>
              <select id="line-panel" value={panelId} {...register('panelId', {onChange: () => {
                setValue('inboundId', '')
                setSelectedRevision(undefined)
                clearErrors('inboundId')
              }})}>
                <option value="">纯模拟 · 不关联主控</option>
                {line?.panelId && !panels.data?.some(panel => panel.id === line.panelId) &&
                  <option value={line.panelId} disabled>{line.panelName}</option>}
                {panels.data?.map(panel => <option value={panel.id} key={panel.id} disabled={!panelAvailable(panel)}>
                  {panel.name}{!panel.enabled ? '（已停用）' : !panelAvailable(panel) ? '（同步失败）' : ''}
                </option>)}
              </select>
            </div>
            {panelId && <div key={panelId} className="field">
              {manual ? <>
                <label htmlFor="line-inbound">入站 ID</label>
                <input id="line-inbound" {...register('inboundId', {onChange: () => setSelectedRevision(undefined)})}
                  aria-invalid={!!errors.inboundId} placeholder="正整数" inputMode="numeric"/>
              </> : <>
                <label htmlFor="line-inbound">关联入站</label>
                <select id="line-inbound" value={inboundId} disabled={!inventory} aria-invalid={!!errors.inboundId}
                  {...register('inboundId', {onChange: () => setSelectedRevision(inventory?.revision)})}>
                  <option value="">请选择入站</option>
                  {inboundId && !selected && <option value={inboundId} disabled>#{inboundId} · 原关联</option>}
                  {choices.map(row => <option key={row.id} value={row.id} disabled={!!row.reason}>{row.label}</option>)}
                </select>
                {inventory && !choices.some(row => !row.reason) && <p>当前没有可新关联的入站。</p>}
                {selected && <p>{selected.label}</p>}
                {inboundId && selectedRevision !== undefined && inventory && inventory.revision !== selectedRevision &&
                  <p role="alert">资源已更新，请重新选择入站。</p>}
                {available && snapshot.isFetching && <p role="status">正在读取本地快照…</p>}
                {available && snapshot.error && <Failure error={snapshot.error}
                  retry={snapshot.error instanceof PanelConflict ? panels.refetch : snapshot.refetch}/>}
                {panels.data && !available && <p>此主控不可新关联。可保留原有入站，或选择「纯模拟」解除关联。</p>}
                {inventory && inboundId && !selected && <p>原入站已不在快照中。可以保留、改选或解除关联。</p>}
              </>}
              {errors.inboundId && <small role="alert">{errors.inboundId.message}</small>}
            </div>}
          </div>
          {manual && <p>此主控尚未同步资源，暂可手动填写入站 ID。同步后可从本地快照选择。</p>}
          {panels.error ? <Failure error={panels.error} retry={panels.refetch}/>
            : !panels.data ? <p role="status">正在加载主控…</p>
            : !panels.data.length && <p>尚无已登记的主控，可先保存纯模拟线路。</p>}
          {line?.activePlanCount ? <p>此线路已启用，正被 {line.activePlanCount} 个在售套餐使用，暂不能停用。</p>
            : <label className="settings-switch">启用线路<input type="checkbox" role="switch" {...register('enabled')}/></label>}
        </>}
      <div className="field">
        <label htmlFor="line-reason">操作原因</label>
        <input id="line-reason" {...register('reason')} placeholder="请填写 2 至 300 字，原因将记入审计日志"
          aria-invalid={!!errors.reason}/>
        {errors.reason && <small role="alert">{errors.reason.message}</small>}
      </div>
      {errors.root && <Notice warn>{errors.root.message} {conflict &&
        <button type="button" className="text-link" onClick={async () => { await refresh(); close() }}>重新载入列表</button>}
      </Notice>}
      <div className="actions justify-end">
        <Button variant="outline" disabled={isSubmitting} onClick={close}>取消</Button>
        <Button type="submit" disabled={conflict || binding.blocked} loading={isSubmitting} variant={remove ? 'danger' : 'primary'}>
          {remove || toggle ? '确认' + title : line ? '保存修改' : '保存线路'}
        </Button>
      </div>
    </form>
  </Modal>
}
