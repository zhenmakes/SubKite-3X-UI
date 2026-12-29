// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import * as Dialog from '@radix-ui/react-dialog'
import { Slot } from '@radix-ui/react-slot'
import { cva, type VariantProps } from 'class-variance-authority'
import { clsx } from 'clsx'
import { AlertCircle, Check, ChevronRight, LoaderCircle, RefreshCw, Route, X } from 'lucide-react'
import type { ComponentProps, ReactNode } from 'react'
import { twMerge } from 'tailwind-merge'
import { formatGB, statusText } from './domain'
import type { Line, UsageCounter } from './api/client'

const buttonVariants = cva('btn', {
  variants: {
    variant: { primary: 'btn-primary', outline: 'btn-outline', plain: 'btn-plain', danger: 'btn-danger' },
    size: { sm: 'btn-sm', base: '', lg: 'btn-lg' },
  },
  defaultVariants: { variant: 'primary', size: 'base' },
})

type ButtonProps = ComponentProps<'button'> & VariantProps<typeof buttonVariants> & {
  asChild?: boolean
  loading?: boolean
}

export function Button({ asChild, variant, size, loading, className, children, ...props }: ButtonProps) {
  const classes = twMerge(clsx(buttonVariants({variant, size}), className))
  if (asChild) return <Slot className={classes}>{children}</Slot>
  return <button type="button" className={classes} {...props} disabled={loading || props.disabled}>
    {loading && <LoaderCircle size={16} className="animate-spin" />}{children}
  </button>
}

type ModalProps = {
  title: ReactNode
  description: string
  close: () => void
  children: ReactNode
  busy?: boolean
}

export function Modal({ title, description, close, children, busy }: ModalProps) {
  return <Dialog.Root open onOpenChange={open => { if (!open && !busy) close() }}>
    <Dialog.Portal>
      <Dialog.Overlay className="modal-overlay" />
      <Dialog.Content className="modal" onOpenAutoFocus={e => {
        if (window.matchMedia('(max-width: 600px)').matches) e.preventDefault()
      }}>
        <Dialog.Title className="pr-8">{title}</Dialog.Title>
        <Dialog.Description className="subtext mt-2 mb-6">{description}</Dialog.Description>
        {children}
        <Dialog.Close className="close-icon" aria-label="关闭" disabled={busy}><X size={20}/></Dialog.Close>
      </Dialog.Content>
    </Dialog.Portal>
  </Dialog.Root>
}

export function Notice({ children, warn = false }: {children: ReactNode; warn?: boolean}) {
  return <div role={warn ? 'alert' : 'status'} className={clsx('notice', warn && 'warn')}>
    <AlertCircle size={16} /> <div>{children}</div>
  </div>
}

export function Failure({ error, retry }: {error: Error; retry?: () => void}) {
  return <Notice warn>{error.message} {retry && <button type="button" onClick={retry} className="text-link ml-1">
    <RefreshCw size={14}/> 重试
  </button>}</Notice>
}

export function Loader() {
  return <div className="flex items-center justify-center gap-2 py-20 dimmed text-sm" role="status">
    <LoaderCircle className="animate-spin" size={19} /> 正在加载…
  </div>
}

export function SiteLogo({url}: {url?: string}) {
  return <img key={url} src={url || '/mark.svg'} width={36} height={36} alt="" referrerPolicy="no-referrer"
    onError={({currentTarget}) => {
      if (currentTarget.getAttribute('src') !== '/mark.svg') currentTarget.src = '/mark.svg'
    }}/>
}

export function Legal() {
  return <div className="legal">
    <span>SubKite © 2026 zhenmakes</span>
    <span>可按 <a href="/LICENSE.txt" target="_blank" rel="noopener">AGPLNC-1.0</a> 分发，不提供担保</span>
    <a href="/NOTICE.txt" target="_blank" rel="noopener">许可声明</a>
  </div>
}

export function Status({ value }: {value: string}) {
  const tone = ['active', 'delivered', 'ready'].includes(value) ? 'ok'
    : ['failed', 'review', 'exhausted', 'paused', 'partial'].includes(value) ? 'attention'
    : ['expired', 'cancelled', 'returned'].includes(value) ? 'off' : 'working'
  return <span className={`status ${tone}`}><i/>{statusText[value] ?? '待确认'}</span>
}

export function LineStatus({ lines, counters }: {lines: Line[]; counters?: UsageCounter[]}) {
  const readings = counters && new Map(counters.map(c => [c.code, c.bytes]))
  return <div className="line-status">
    {lines.map(line => <div key={line.code}>
      <Route size={15} className="dimmed" aria-hidden/>{line.name}
      {readings && <small className="line-reading" title={readings.has(line.code) ? readings.get(line.code) + ' 字节' : undefined}>
        {readings.has(line.code) ? formatGB(readings.get(line.code)!) : '未采集'}
      </small>}
      <span className={line.status === 'ready' ? 'ready' : 'dimmed'}>
        {line.status === 'ready' ? <><Check size={13}/> 就绪</> : line.status === 'failed' ? '失败' : '待确认'}
      </span>
    </div>)}
  </div>
}

export function Details({ rows }: {rows: [string, ReactNode][]}) {
  return <dl className="details">{rows.map(([name, value]) => <div key={name}>
    <dt>{name}</dt><dd>{value}</dd>
  </div>)}</dl>
}

export function ViewAction({ onClick, children = '详情' }: {onClick: () => void, children?: ReactNode}) {
  return <button className="text-link" onClick={onClick}>{children} <ChevronRight size={15}/></button>
}
