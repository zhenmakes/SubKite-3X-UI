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
import { useController, useForm, useWatch } from 'react-hook-form'
import type { z } from 'zod'
import {
  operations, refresh, SupportConflict, useAdminLines, useAdminPlans, useAdminUsers,
  type AdminLine, type AdminPlan, type AdminUser, type User,
} from './api/admin'
import { dateTime, deliveryName, formatGB, money } from './domain'
import { billingMonths, periodName, planSummary, resetRule } from './billing'
import { canPublish, maxPlanLines, planDefaults, planInput, reasonInput } from './plan-input'
import { Records, RecordItem } from './records'
import { Button, Failure, Loader, Modal, Notice } from './ui'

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
  const conflict = action.error instanceof SupportConflict
  return <Modal close={close} title={title} description={description} busy={action.isPending}>
    <form className="form-grid" onSubmit={e => {
      e.preventDefault()
      if (valid.success && !conflict && !action.isPending) action.mutate(valid.data)
    }}>
      <Notice warn={danger}>{warning}</Notice>
      <label className="field">操作原因
        <textarea rows={3} required value={reason} placeholder="请填写 2 至 300 字，原因将记入审计日志"
          disabled={conflict || action.isPending} onChange={e => setReason(e.target.value)}/>
        {reason && !valid.success && <small role="alert">{valid.error.issues[0].message}</small>}
      </label>
      {conflict ? <Notice warn>账号状态或客服权限已变更，请返回用户列表核对最新角色后重新操作。</Notice>
        : action.error && <Failure error={action.error}/>}
      <div className="actions justify-end">
        <Button disabled={action.isPending} onClick={close} variant="outline">{conflict ? '返回用户列表' : '取消'}</Button>
        <Button type="submit" loading={action.isPending} disabled={!valid.success || conflict} variant={danger ? 'danger' : 'primary'}>
          确认{title}
        </Button>
      </div>
    </form>
  </Modal>
}

function roleName(user: AdminUser) {
  if (user.role === 'admin') return '管理员'
  return user.role === 'support' ? '客服' : '普通用户'
}

type UserAction = {mode: 'status' | 'support'; target: AdminUser}

function UserChange({action: {mode, target}, close}: {action: UserAction; close: () => void}) {
  const support = target.role === 'support'
  if (mode === 'support') return <ConfirmChange title={support ? '撤销客服' : '授予客服'} description={target.email}
    warning={(support ? '撤销后，该账号只能处理自己的工单。'
      : '授予后，该账号可查看、回复和关闭所有用户的工单，并查看关联订单或订阅的进度。') +
      '确认后，该账号将在所有设备上退出登录。'}
    danger={support} close={close}
    submit={reason => operations.setSupport(target.id, {enabled: !support, revision: target.supportRevision, reason})}/>
  return <ConfirmChange title={target.disabledAt ? '启用用户' : '禁用用户'} description={target.email}
    warning={target.disabledAt
      ? '启用后用户需要重新登录，仍在有效期内的订阅可恢复下载。客服权限不会自动恢复。3X-UI 客户端状态将异步同步到主控。'
      : '该用户将退出登录，并暂时无法登录和下载订阅。订阅的有效期继续计算。系统将异步停用该用户的 3X-UI 客户端。' +
        (support ? '同时撤销客服权限，重新启用时不会自动恢复。' : '')}
    danger={!target.disabledAt} close={close}
    submit={reason => operations[target.disabledAt ? 'enable' : 'disable'](target.id, reason)}/>
}

export function ManageUsers({user}: {user: User}) {
  const [action, setAction] = useState<UserAction>()
  const {data, error, refetch} = useAdminUsers(user)
  if (error) return <Failure error={error} retry={refetch}/>
  if (!data) return <Loader/>
  const columns: ColumnDef<AdminUser>[] = [
    {header: '账号 / 用户编号', id: 'item', accessorFn: u => [u.email, u.id, roleName(u)].join(' '),
      cell: ({row: {original: u}}) => <RecordItem name={u.email} id={u.id} kind={roleName(u)}/>},
    {header: '注册时间', accessorFn: u => dateTime(u.createdAt)},
    {header: '订单 / 订阅', accessorFn: u => `${u.orders} / ${u.subscriptions}`},
    {header: '状态', id: 'status', accessorFn: u => u.disabledAt ? '已禁用' : '正常',
      cell: ({row: {original: u}}) => u.disabledAt
        ? <span className="status attention" title={dateTime(u.disabledAt)}><i/>已禁用</span>
        : <span className="status ok"><i/>正常</span>},
    {header: '操作', id: 'actions', cell: ({row: {original: target}}) => target.role === 'admin' ? '—' :
      <div className="actions justify-end">
        {!target.disabledAt && <button className="text-link" onClick={() => setAction({mode: 'support', target})}>
          {target.role === 'support' ? '撤销客服' : '授予客服'}
        </button>}
        <button className="text-link" onClick={() => setAction({mode: 'status', target})}>
          {target.disabledAt ? '启用' : '禁用'}
        </button>
      </div>},
  ]
  return <>
    <Records rows={data} columns={columns} placeholder="搜索邮箱、用户编号或角色" label="用户管理"/>
    {action && <UserChange action={action} close={() => setAction(undefined)}/>}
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
  const ready = (plan: AdminPlan) => canPublish(plan.lineCodes, lines, plan.autoDelivery)
  const columns: ColumnDef<AdminPlan>[] = [
    {header: '套餐 / 套餐编号', id: 'item', accessorFn: p => [p.name, p.id, deliveryName(p), ...p.lines, ...p.lineCodes].join(' '),
      cell: ({row: {original: p}}) => <>
        <RecordItem name={p.name} id={p.id}/>
        <div className="plan-line-summary">
          {deliveryName(p)} · {p.lines.length} 条线路 · {p.lines.slice(0, 2).join('、')}{p.lines.length > 2 && ' 等'}
          {!ready(p) && <span>{p.autoDelivery ? '自动交付不可用，请检查主控和线路' : '请先编辑套餐，替换不可用线路'}</span>}
        </div>
      </>},
    {header: '价格 / 有效期 / 流量', accessorFn: p => planSummary(p),
      cell: ({row: {original: p}}) => p.periods?.length ? <>
        每月 {formatGB(p.quotaBytes)}
        <div className="plan-line-summary">{p.periods.map(period =>
          <div key={period.months}>{periodName[period.months]} {money(period.priceMinor, p.currency)}</div>)}</div>
      </> : planSummary(p)},
    {header: '加购流量包', accessorFn: p => `${money(p.topupMinor, p.currency)} · ${formatGB(p.topupBytes)}`},
    {header: '状态', id: 'status', accessorFn: p => p.active ? '已上架' : '已下架',
      cell: ({row: {original: p}}) => p.active
        ? <span className="status ok"><i/>已上架</span>
        : <span className="status off"><i/>已下架</span>},
    {header: '操作', id: 'actions', cell: ({row: {original: plan}}) => <div className="actions justify-end">
      <button className="text-link" onClick={() => setAction({mode: 'edit', plan})}>编辑</button>
      <button className="text-link" disabled={!plan.active && !ready(plan)}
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
        : toggle.autoDelivery ? '上架后，正式付款或管理员赠送会自动在 3X-UI 主控创建客户端。'
        : '上架后，套餐将出现在选购页，用户可以下单。'}
      danger={toggle.active} close={close}
      submit={reason => {
        const {name, priceMinor, days, quotaBytes, topupMinor, topupBytes, revision, active, lineCodes} = toggle
        return operations.updatePlan(toggle.id, {
          name, priceMinor, days, quotaBytes, topupMinor, topupBytes, revision, lineCodes, active: !active, reason,
          autoDelivery: !!toggle.autoDelivery, periods: toggle.periods,
        })
      }}/>}
  </>
}

const fields = [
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
  const {field: auto} = useController({control, name: 'autoDelivery'})
  const {field: mode} = useController({control, name: 'mode'})
  const monthly = mode.value === 'monthly'
  const prices = useWatch({control, name: 'prices'})
  const ready = canPublish(selected.value, lines, true)
  const panel = lines.find(line => line.code === selected.value[0])?.panelName
  const submit = handleSubmit(async body => {
    const unavailable = body.lineCodes.some(code => !lines.some(line =>
      line.code === code && (line.enabled || (!body.active && plan?.lineCodes.includes(code)))))
    if (unavailable) {
      setError('lineCodes', {message: '请移除不可用的线路后再保存'})
      return
    }
    if (body.autoDelivery && !ready) return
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
    description={plan ? '已有订单和订阅保留原交付方式与线路。续费和加购使用最新价格。' : '创建后不能切换计费模式。可保存为下架状态，稍后上架。'}>
    <form className="form-grid plan-form" onSubmit={submit} noValidate>
      <div className="plan-fields">
        <label className="field">套餐名称
          <input {...register('name')} placeholder="例如「轻量月包」" maxLength={96} autoComplete="off" aria-invalid={!!errors.name}/>
          {errors.name && <small role="alert">{errors.name.message}</small>}
        </label>
        <label className="field">计费模式
          <select {...mode} disabled={!!plan || isSubmitting} className="grant-delivery">
            <option value="fixed">固定天数</option>
            <option value="monthly">按月重置</option>
          </select>
        </label>
      </div>
      {monthly && <fieldset className="plan-periods">
        <legend>计费周期 <span>勾选后填写各周期总价（元）</span></legend>
        <div className="plan-fields">
          {billingMonths.map((months, i) => <div className="field" key={months}>
            <label className="publish-choice">
              <input type="checkbox" {...register(`prices.${i}.enabled`)}/>{periodName[months]}
            </label>
            <input {...register(`prices.${i}.value`)} aria-label={periodName[months] + '总价（元）'}
              disabled={!prices[i].enabled} maxLength={12} inputMode="decimal" autoComplete="off"
              placeholder={prices[i].enabled ? '请输入总价' : '未启用'} aria-invalid={!!errors.prices?.[i]?.value}/>
            {prices[i].enabled && errors.prices?.[i]?.value && <small role="alert">{errors.prices[i].value.message}</small>}
          </div>)}
        </div>
        {errors.mode && !prices.some(p => p.enabled) && <p role="alert">{errors.mode.message}</p>}
        <p className="subtext">{resetRule}加购仅当期有效。续费沿用原月额度，不提前重置。</p>
      </fieldset>}
      <div className="plan-fields">
        {fields.map(([key, label, placeholder, inputMode]) => monthly && (key === 'days' || key === 'priceMinor') ? null : <label
          className={'field' + (key === 'quotaBytes' ? ' col-span-full' : '')} key={key}>
          {monthly && key === 'quotaBytes' ? '每月流量（GiB）' : label}
          <input {...register(key)} placeholder={placeholder} inputMode={inputMode} aria-invalid={!!errors[key]}
            maxLength={12} autoComplete="off"/>
          {errors[key] && <small role="alert">{errors[key]?.message}</small>}
        </label>)}
      </div>
      <LineSelection lines={lines} codes={selected.value} update={selected.onChange} error={errors.lineCodes?.message}/>
      <div className="field">
        <label htmlFor="plan-delivery">交付方式</label>
        <select {...auto} id="plan-delivery" className="grant-delivery"
          value={auto.value ? 'automatic' : 'local'} onChange={e => auto.onChange(e.target.value === 'automatic')}
          aria-describedby="plan-delivery-help" disabled={isSubmitting}>
          <option value="local">本地交付 · 仅直连样例</option>
          <option value="automatic" disabled={!ready}>3X-UI 自动交付</option>
        </select>
        <p id="plan-delivery-help" className="subtext text-xs font-normal" aria-live="polite">
          {ready ? auto.value
            ? <>正式付款或管理员赠送后，将在「{panel}」创建真实客户端。多条线路共享额度，不支持沙箱付款。</>
            : <>全部线路可在「{panel}」自动交付。当前仅交付本地样例。</>
            : '自动交付要求全部线路关联指定主控上可用的 VLESS 入站，请在面板管理和线路管理中核对。'}
        </p>
      </div>
      <label className="field">操作原因
        <textarea {...register('reason')} rows={2} maxLength={300} placeholder="请填写 2 至 300 字，原因将记入审计日志" aria-invalid={!!errors.reason}/>
        {errors.reason && <small role="alert">{errors.reason.message}</small>}
      </label>
      {errors.root && <Notice warn>{errors.root.message}</Notice>}
      <div className="actions justify-end">
        {!plan && <label className="publish-choice"><input type="checkbox" {...register('active')}/>立即上架</label>}
        <Button variant="outline" onClick={close} disabled={isSubmitting}>取消</Button>
        <Button type="submit" loading={isSubmitting} disabled={(auto.value && !ready) || (!lines.some(line => line.enabled) && !plan)}>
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
          <div>{name} <span className="mono">{code}</span>{!line?.enabled ? <strong>不可用</strong>
            : line.autoDelivery && <span> · 可自动交付</span>}</div>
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
        {available.map(line => <option key={line.code} value={line.code}>{line.name} · {line.code}{line.autoDelivery && ' · 可自动交付'}</option>)}
      </select>
      <Button variant="outline" size="sm" onClick={() => update([...codes, next.code])}><Plus size={14}/>添加线路</Button>
    </div> : <p>{full ? '已选满 16 条线路' : codes.length ? '已选全部可用线路' : '请先在「线路管理」中启用线路'}</p>}
    {codes.length > 0 && !canPublish(codes, lines) && <p className="line-warning">存在不可用的线路，替换或移除后才能上架。</p>}
    {error && <p role="alert">{error}</p>}
  </fieldset>
}
