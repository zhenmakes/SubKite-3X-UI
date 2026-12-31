// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useRef, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { AlertTriangle, CheckCircle2 } from 'lucide-react'
import { NoResponse, operations, refresh, UsageConflict, type Subscription, type UsageInput } from './api/admin'
import { dateTime, formatGB, usage } from './domain'
import { reasonInput } from './plan-input'
import { previewUsage, readingBytes, readingText, trustedReadings, usageAttempt, type UsageUnit } from './usage-input'
import { Button, Details, Failure, Modal, Notice } from './ui'
import './usage.css'

function ReportResult({sub, close}: {sub: Subscription; close: () => void}) {
  const Icon = sub.usageReview ? AlertTriangle : CheckCircle2
  return <Modal title={sub.usageReview ? '计数回退，待核对' : '用量已更新'} description={sub.planName} close={close}>
    <Details rows={[
      [sub.monthlyQuotaBytes ? '本期已用' : '当前已用', formatGB(sub.usedBytes) + ' · ' + sub.usedBytes + ' 字节'],
      ['剩余流量', usage(sub.usedBytes, sub.totalBytes).remaining],
      ['可信采集时间', sub.usageAt ? dateTime(sub.usageAt) : '未采集'],
    ]}/>
    <Notice warn={sub.usageReview}>{sub.usageReview
      ? '本批次未计入用量。请核对所有线路，读数追平上次可信值后再提交。'
      : sub.status === 'exhausted' ? '该订阅的共享流量已用尽。' : '已保存本次模拟采集记录。'}</Notice>
    <Button className="w-full mt-5" onClick={close}><Icon size={16} aria-hidden/>完成</Button>
  </Modal>
}

export function UsageReport({sub, close}: {sub: Subscription; close: () => void}) {
  const prior = trustedReadings(sub)
  const [unit, setUnit] = useState<UsageUnit>(() =>
    prior.some(n => n && readingText(n, 'GiB').length > 12) ? '字节' : 'GiB')
  const [values, setValues] = useState(() => prior.map(n => n ? readingText(n, unit) : ''))
  const [reason, setReason] = useState('')
  const previous = useRef<UsageInput>(undefined)
  const readings = values.map(value => readingBytes(value, unit))
  const preview = previewUsage(sub, readings)
  const why = reasonInput.safeParse(reason)
  const action = useMutation({
    networkMode: 'always',
    mutationFn: (input: UsageInput) => operations.reportUsage(sub.id, input),
    onSuccess: () => refresh(),
    onError: error => { if (error instanceof UsageConflict) return refresh() },
  })
  const conflict = action.error instanceof UsageConflict
  const locked = action.isPending || conflict
  const invalid = readings.some(n => n === undefined)
  const review = !!preview.regressions?.length
  const submit = () => {
    if (locked || !preview.counters || !why.success) return
    previous.current = usageAttempt(sub.version, preview.counters, why.data, previous.current)
    action.mutate(previous.current)
  }
  if (action.isSuccess) return <ReportResult sub={action.data} close={close}/>
  return <Modal title="录入模拟用量" description={sub.planName + ' · ' + sub.id} close={close} busy={action.isPending}>
    <form className="usage-report form-grid" onSubmit={event => { event.preventDefault(); submit() }}>
      <div className="usage-balance">
        <span>{sub.monthlyQuotaBytes && '本期'}已用 {formatGB(sub.usedBytes)} / 共 {formatGB(sub.totalBytes)}</span>
        <span>剩余 {usage(sub.usedBytes, sub.totalBytes).remaining}</span>
      </div>
      <div className="usage-heading">
        <h3>各线路累计读数</h3>
        <div className="inbox-switch" role="group" aria-label="读数单位">
          {(['GiB', '字节'] as const).map(next => <button type="button" aria-pressed={unit === next} key={next}
            disabled={locked || invalid} onClick={() => {
              setValues(readings.map(n => readingText(n!, next)))
              setUnit(next)
            }}>{next}</button>)}
        </div>
      </div>
      <p className="usage-note">{sub.usageAt ? '可信采集时间 ' + dateTime(sub.usageAt) + '。' : '尚未采集，首次从零起算。'}
        {sub.monthlyQuotaBytes && '每月重置本期用量，各线路累计读数不清零。'}
        请填写累计用量，系统按差值计入。{unit === 'GiB' && 'GiB 换算后四舍五入到字节。'}
      </p>
      {sub.usageReview && <Notice warn>上次采集出现计数回退，已回填最后可信读数。</Notice>}
      <div className="usage-fields">
        {sub.lines.map((line, i) => <label key={line.code} className="field">
          <span>{line.name} <span className="dimmed">{line.code}</span></span>
          <input value={values[i]} disabled={locked} aria-label={line.name + ' 累计用量'} aria-invalid={readings[i] === undefined}
            inputMode={unit === '字节' ? 'numeric' : 'decimal'} autoComplete="off"
            onChange={e => setValues(values.map((n, index) => i === index ? e.target.value : n))}/>
          <span className="usage-note">{prior[i] === undefined ? '缺少可信读数' : '基准 ' + prior[i] + ' 字节'}</span>
          {readings[i] === undefined
            ? <small role="alert">{unit === '字节' ? '请输入非负整数字节数' : '请输入有效的非负 GiB 数值'}</small>
            : preview.regressions?.includes(line.code) ? <small>读数回退</small>
            : <span className="usage-note">本次 {readings[i]} 字节</span>}
        </label>)}
      </div>
      {preview.error ? !invalid && <Notice warn>{preview.error}</Notice> : <>
        <div className="usage-balance" role="status">
          <span>本次新增 <strong>{formatGB(preview.delta)}</strong>（{preview.delta} 字节）</span>
          <span>预计已用 {formatGB(preview.projected)}</span>
        </div>
        {review ? <Notice warn>有线路计数回退，整批读数将标记为待核对，不会增加用量。</Notice>
          : BigInt(preview.projected) >= BigInt(sub.totalBytes) && <Notice warn>提交后共享流量将处于用尽状态。</Notice>}
      </>}
      <label className="field">操作原因
        <textarea value={reason} onChange={e => setReason(e.target.value)} disabled={locked} rows={2}
          aria-label="操作原因" placeholder="请填写 2 至 300 字，原因将记入审计日志"/>
        {reason && !why.success && <small role="alert">{why.error.issues[0].message}</small>}
      </label>
      {conflict ? <Notice warn>订阅或采集记录已变更，请返回列表核对最新读数后重新录入。</Notice>
        : action.error instanceof NoResponse ? <Notice warn>未收到服务器响应。直接重试会沿用原采集时间和请求编号。</Notice>
        : action.error && <Failure error={action.error}/>}
      <div className="actions justify-end">
        <Button disabled={action.isPending} variant="outline" onClick={close}>{conflict ? '返回列表' : '取消'}</Button>
        <Button type="submit" loading={action.isPending} disabled={conflict || !why.success || !preview.counters}>
          {review ? '确认记录回退' : '确认录入'}
        </Button>
      </div>
    </form>
  </Modal>
}
