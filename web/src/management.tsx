// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useRef, useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { ArrowDown, ArrowUp, Plus, X } from 'lucide-react'
import { useController, useForm } from 'react-hook-form'
import type { z } from 'zod'
import {
  operations, refresh, useAdminLines, useAdminPlans, useAdminUsers, type AdminLine, type AdminPlan, type AdminUser, type User,
} from './api/client'
import { dateTime, formatGB, money } from './domain'
import { canPublish, maxPlanLines, planDefaults, planInput, reasonInput } from './plan-input'
import { Records, RecordItem } from './records'
import { Button, Failure, Loader, Modal, Notice, ViewAction } from './ui'

function ConfirmChange({title, description, warning, close, submit, danger}: {
  title: string; description: string; warning: string; close: () => void
  submit: (reason: string) => Promise<unknown>; danger: boolean
}) {
  const [reason, setReason] = useState('')
  const action = useMutation({
    mutationFn: submit,
    onSuccess: async () => { await refresh(); close() },
    onError: () => refresh(),
  })
  const valid = reasonInput.safeParse(reason)
  return <Modal close={close} title={title} description={description} busy={action.isPending}>
    <form className="form-grid" onSubmit={e => { e.preventDefault(); if (valid.success) action.mutate(valid.data) }}>
      <Notice warn={danger}>{warning}</Notice>
      <label className="field">操作原因
        <textarea rows={3} required maxLength={300} value={reason} placeholder="请填写 2 至 300 字，原因将记入审计日志"
          onChange={e => setReason(e.target.value)}/>
      </label>
      {action.error && <Failure error={action.error}/>}
      <div className="actions justify-end">
        <Button disabled={action.isPending} onClick={close} variant="outline">取消</Button>
        <Button type="submit" loading={action.isPending} disabled={!valid.success} variant={danger ? 'danger' : 'primary'}>
          确认{title}
        </Button>
      </div>
    </form>
  </Modal>
}

export function ManageUsers({user}: {user: User}) {
  const [target, setTarget] = useState<AdminUser>()
  const {data, error, refetch} = useAdminUsers(user)
  if (error) return <Failure error={error} retry={refetch}/>
  if (!data) return <Loader/>
  const columns: ColumnDef<AdminUser>[] = [
    {header: '账号 / 用户编号', id: 'item', accessorFn: u => [u.email, u.id].join(' '),
      cell: ({row: {original: u}}) => <RecordItem name={u.email} id={u.id} kind={u.role === 'admin' ? '管理员' : ''}/>},
    {header: '注册时间', accessorFn: u => dateTime(u.createdAt)},
    {header: '订单 / 订阅', accessorFn: u => `${u.orders} / ${u.subscriptions}`},
    {header: '状态', id: 'status', accessorFn: u => u.disabledAt ? '已禁用' : '正常',
      cell: ({row: {original: u}}) => u.disabledAt
        ? <span className="status attention" title={dateTime(u.disabledAt)}><i/>已禁用</span>
        : <span className="status ok"><i/>正常</span>},
    {header: '操作', id: 'actions', cell: ({row: {original: u}}) => u.role === 'admin' ? '—' :
      <ViewAction onClick={() => setTarget(u)}>{u.disabledAt ? '启用' : '禁用'}</ViewAction>},
  ]
  return <>
    <Records rows={data} columns={columns} placeholder="搜索邮箱或用户编号" label="用户管理"/>
    {target && <ConfirmChange title={target.disabledAt ? '启用用户' : '禁用用户'} description={target.email}
      warning={target.disabledAt
        ? '启用后用户需要重新登录，仍在有效期内的订阅可恢复下载。'
        : '该用户将退出登录，并暂时无法登录和下载订阅。订阅的有效期继续计算。'}
      danger={!target.disabledAt} close={() => setTarget(undefined)}
      submit={reason => operations[target.disabledAt ? 'enable' : 'disable'](target.id, reason)}/>}
  </>
}

type PlanAction = {mode: 'edit'; plan?: AdminPlan} | {mode: 'toggle'; plan: AdminPlan}

export function ManagePlans({user}: {user: User}) {
  const [action, setAction] = useState<PlanAction>()
  const {data, error, refetch} = useAdminPlans(user)
  const {data: lines, error: linesError, refetch: reloadLines} = useAdminLines(user)
  if (error) return <Failure error={error} retry={refetch}/>
  if (linesError) return <Failure error={linesError} retry={reloadLines}/>
  if (!data || !lines) return <Loader/>
  const close = () => setAction(undefined)
  const publishBlocked = (plan: AdminPlan) => !plan.active && !canPublish(plan.lineCodes, lines)
  const columns: ColumnDef<AdminPlan>[] = [
    {header: '套餐 / 套餐编号', id: 'item', accessorFn: p => [p.name, p.id, ...p.lines, ...p.lineCodes].join(' '),
      cell: ({row: {original: p}}) => <>
        <RecordItem name={p.name} id={p.id}/>
        <div className="plan-line-summary">
          {p.lines.length} 条线路 · {p.lines.slice(0, 2).join('、')}{p.lines.length > 2 && ' 等'}
          {publishBlocked(p) && <span>请先编辑套餐，替换不可用线路</span>}
        </div>
      </>},
    {header: '价格 / 有效期 / 流量', accessorFn: p => `${money(p.priceMinor, p.currency)} · ${p.days} 天 · ${formatGB(p.quotaBytes)}`},
    {header: '加购流量包', accessorFn: p => `${money(p.topupMinor, p.currency)} · ${formatGB(p.topupBytes)}`},
    {header: '状态', id: 'status', accessorFn: p => p.active ? '已上架' : '已下架',
      cell: ({row: {original: p}}) => p.active
        ? <span className="status ok"><i/>已上架</span>
        : <span className="status off"><i/>已下架</span>},
    {header: '操作', id: 'actions', cell: ({row: {original: plan}}) => <div className="actions justify-end">
      <button className="text-link" onClick={() => setAction({mode: 'edit', plan})}>编辑</button>
      <button className="text-link" disabled={publishBlocked(plan)}
        onClick={() => setAction({mode: 'toggle', plan})}>{plan.active ? '下架' : '上架'}</button>
    </div>},
  ]
  const toggle = action?.mode === 'toggle' ? action.plan : undefined
  return <>
    <Records rows={data} columns={columns} placeholder="搜索套餐、编号或线路" label="套餐管理"
      action={<Button size="sm" onClick={() => setAction({mode: 'edit'})}><Plus size={15}/>新建套餐</Button>}/>
    {action?.mode === 'edit' && <PlanEditor plan={action.plan} lines={lines} close={close}/>}
    {toggle && <ConfirmChange title={toggle.active ? '下架套餐' : '上架套餐'} description={toggle.name}
      warning={toggle.active
        ? '下架后用户暂时无法新购、续费或加购，已有订单和订阅的权益保持不变。'
        : '上架后，套餐将出现在选购页，用户可以下单。'}
      danger={toggle.active} close={close}
      submit={reason => {
        const {name, priceMinor, days, quotaBytes, topupMinor, topupBytes, revision, active, lineCodes} = toggle
        return operations.updatePlan(toggle.id, {
          name, priceMinor, days, quotaBytes, topupMinor, topupBytes, revision, lineCodes, active: !active, reason,
        })
      }}/>}
  </>
}

const fields = [
  ['name', '套餐名称', '例如「轻量月包」', 'text'],
  ['days', '有效期（天）', '1 – 3660', 'numeric'],
  ['priceMinor', '套餐价格（元）', '19.00', 'decimal'],
  ['quotaBytes', '套餐流量（GiB）', '100', 'numeric'],
  ['topupMinor', '加购价格（元）', '5.00', 'decimal'],
  ['topupBytes', '加购流量（GiB）', '20', 'numeric'],
] as const

function PlanEditor({plan, lines, close}: {plan?: AdminPlan; lines: AdminLine[]; close: () => void}) {
  const {register, handleSubmit, control, formState: {errors, isSubmitting}, setError} =
    useForm<z.input<typeof planInput>, unknown, z.output<typeof planInput>>({
      resolver: zodResolver(planInput),
      defaultValues: planDefaults(plan, lines),
    })
  const {field: selected} = useController({control, name: 'lineCodes'})
  const submit = handleSubmit(async body => {
    const unavailable = body.lineCodes.some(code => !lines.some(line =>
      line.code === code && (line.enabled || (!body.active && plan?.lineCodes.includes(code)))))
    if (unavailable) {
      setError('lineCodes', {message: '请移除不可用的线路后再保存'})
      return
    }
    try {
      if (plan) await operations.updatePlan(plan.id, {...body, revision: plan.revision})
      else await operations.createPlan(body)
      await refresh()
      close()
    } catch (err) {
      setError('root', {message: err instanceof Error ? err.message : '保存失败，请重试。'})
      void refresh()
    }
  })
  return <Modal title={plan ? '编辑套餐' : '新建套餐'} close={close} busy={isSubmitting}
    description={plan ? '仅影响后续下单。已有订阅续费或加购时保留原线路。' : '选择模拟线路并设置价格。可保存为下架状态，稍后上架。'}>
    <form className="form-grid plan-form" onSubmit={submit} noValidate>
      <div className="plan-fields">
        {fields.map(([key, label, placeholder, inputMode]) => <label className="field" key={key}>
          {label}
          <input {...register(key)} placeholder={placeholder} inputMode={inputMode} aria-invalid={!!errors[key]}
            maxLength={key === 'name' ? 96 : 12} autoComplete="off"/>
          {errors[key] && <small role="alert">{errors[key]?.message}</small>}
        </label>)}
      </div>
      <LineSelection lines={lines} codes={selected.value} update={selected.onChange} error={errors.lineCodes?.message}/>
      <label className="field">操作原因
        <textarea {...register('reason')} rows={2} maxLength={300} placeholder="请填写 2 至 300 字，原因将记入审计日志" aria-invalid={!!errors.reason}/>
        {errors.reason && <small role="alert">{errors.reason.message}</small>}
      </label>
      {errors.root && <Notice warn>{errors.root.message}</Notice>}
      <div className="actions justify-end">
        {!plan && <label className="publish-choice"><input type="checkbox" {...register('active')}/>立即上架</label>}
        <Button variant="outline" onClick={close} disabled={isSubmitting}>取消</Button>
        <Button type="submit" loading={isSubmitting} disabled={!lines.some(line => line.enabled) && !plan}>
          {plan ? '保存修改' : '创建套餐'}
        </Button>
      </div>
    </form>
  </Modal>
}

function LineSelection({lines, codes, update, error}: {
  lines: AdminLine[]; codes: string[]; update: (codes: string[]) => void; error?: string
}) {
  const [choice, setChoice] = useState('')
  const picker = useRef<HTMLSelectElement>(null)
  const available = lines.filter(line => line.enabled && !codes.includes(line.code))
  const next = available.find(line => line.code === choice) ?? available[0]
  const full = codes.length >= maxPlanLines
  const move = (index: number, offset: number) => {
    const target = index + offset
    if (target < 0 || target >= codes.length) return
    const copy = [...codes]
    copy.splice(target, 0, ...copy.splice(index, 1))
    update(copy)
  }
  return <fieldset className="plan-lines">
    <legend>套餐线路 <span aria-live="polite">{codes.length} / {maxPlanLines}</span></legend>
    <ol aria-label="已选线路" aria-live="polite">
      {codes.map((code, index) => {
        const line = lines.find(line => line.code === code)
        const name = line?.name || code
        return <li key={code}>
          <span className="line-position">{index + 1}</span>
          <div>{name} <span className="mono">{code}</span>{!line?.enabled && <strong>不可用</strong>}</div>
          <button type="button" aria-label={'上移 ' + name} aria-disabled={!index}
            onClick={() => move(index, -1)}><ArrowUp size={15}/></button>
          <button type="button" aria-label={'下移 ' + name} aria-disabled={index === codes.length - 1}
            onClick={() => move(index, 1)}><ArrowDown size={15}/></button>
          <button type="button" aria-label={'移除 ' + name} onClick={() => {
            update(codes.filter(value => value !== code))
            requestAnimationFrame(() => picker.current?.focus())
          }}><X size={15}/></button>
        </li>
      })}
    </ol>
    {next && !full ? <div className="line-picker">
      <select ref={picker} aria-label="可选线路" value={next.code} onChange={e => setChoice(e.target.value)}>
        {available.map(line => <option key={line.code} value={line.code}>{line.name} · {line.code}</option>)}
      </select>
      <Button variant="outline" size="sm" onClick={() => update([...codes, next.code])}><Plus size={14}/>添加线路</Button>
    </div> : <p>{full ? '已选满 16 条线路' : codes.length ? '已选全部可用线路' : '请先在「线路管理」中启用线路'}</p>}
    {codes.length > 0 && !canPublish(codes, lines) && <p className="line-warning">存在不可用的线路，替换或移除后才能上架。</p>}
    {error && <p role="alert">{error}</p>}
  </fieldset>
}
