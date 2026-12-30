// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useEffect, useState, type ReactNode } from 'react'
import * as Dialog from '@radix-ui/react-dialog'
import { Link, useRouter, useRouterState } from '@tanstack/react-router'
import { Headset, Menu, PanelLeftClose, PanelLeftOpen, RefreshCw, X } from 'lucide-react'
import { adminLocation, sections, useAdminSection, type AdminView } from './admin-sections'
import { refresh, type User } from './api/admin'
import { SessionControls } from './session-controls'
import { ThemePicker } from './theme'
import { Legal, SiteLogo } from './ui'
import './staff-shell.css'

const preference = 'subkite.admin.sidebarCollapsed'

function readPreference() {
  try { return localStorage.getItem(preference) === 'true' }
  catch { return false }
}

type StaffProps = {user: User; name: string; logo?: string}

function StaffMenu({user, name, logo, selected, collapsed, onToggle}: StaffProps & {
  selected?: AdminView; collapsed?: boolean; onToggle?: () => void
}) {
  const label = collapsed ? '展开侧栏' : '收起侧栏'
  const ToggleIcon = collapsed ? PanelLeftOpen : PanelLeftClose
  return <>
    <div className="staff-brand">
      <Link to="/admin" className="logo" aria-label={name + ' 管理后台'} title={name}>
        <SiteLogo url={logo}/><span>{name}</span>
      </Link>
      {onToggle
        ? <button className="staff-icon" onClick={onToggle} aria-label={label} title={label}
          aria-expanded={!collapsed}><ToggleIcon size={17} aria-hidden/></button>
        : <Dialog.Close className="staff-icon" aria-label="关闭导航菜单"><X size={19} aria-hidden/></Dialog.Close>}
    </div>
    <nav aria-label="主导航" className="staff-nav">
      {user.role === 'support'
        ? <Link to="/admin" className="staff-link" title="客服工作台" aria-label="客服工作台"
          aria-current={selected ? 'page' : undefined}><Headset aria-hidden/><span>客服工作台</span></Link>
        : sections.map(({label, items}) => <div key={label} className="staff-group"
          role={label ? 'group' : undefined} aria-label={label || undefined}>
          {label && <div className="staff-group-label" aria-hidden>{label}</div>}
          {items.map(({id, name, icon: Icon}) =>
            <Link key={id} {...adminLocation(id)} activeOptions={{exact: true}} className="staff-link"
              aria-label={name} title={collapsed ? name : undefined} aria-current={id === selected ? 'page' : undefined}>
              <Icon aria-hidden/><span>{name}</span>
            </Link>)}
        </div>)}
    </nav>
    <div className="session-controls">
      <SessionControls user={user}/>
      <ThemePicker placement="sidebar"/>
    </div>
  </>
}

function MobileMenu(props: StaffProps & {selected?: AdminView}) {
  const router = useRouter()
  const [open, setOpen] = useState(false)
  useEffect(() => {
    if (!open) return
    const desktop = window.matchMedia('(width > 880px)')
    const close = () => setOpen(false)
    desktop.addEventListener('change', close)
    const unsubscribe = router.subscribe('onBeforeNavigate', close)
    return () => {
      desktop.removeEventListener('change', close)
      unsubscribe()
    }
  }, [open, router])
  return <Dialog.Root open={open} onOpenChange={setOpen}>
    <Dialog.Trigger className="staff-icon staff-trigger" aria-label="打开导航菜单"><Menu size={21} aria-hidden/></Dialog.Trigger>
    <Dialog.Portal>
      <Dialog.Overlay className="staff-backdrop"/>
      <Dialog.Content className="staff-sidebar staff-drawer" aria-describedby={undefined}
        onOpenAutoFocus={event => {
          if (!(event.target instanceof HTMLElement)) return
          const current = event.target.querySelector<HTMLElement>('nav [aria-current=page]')
          if (current) {
            event.preventDefault()
            current.focus()
          }
        }}
        onEscapeKeyDown={event => {
          if (event.target instanceof Element && event.target.closest('[role=menu]')) event.preventDefault()
        }}
        onClick={event => {
          if (event.target instanceof Element && event.target.closest('a')) setOpen(false)
        }}>
        <Dialog.Title className="sr-only">导航菜单</Dialog.Title>
        <StaffMenu {...props}/>
      </Dialog.Content>
    </Dialog.Portal>
  </Dialog.Root>
}

export function StaffShell({children, ...props}: StaffProps & {children: ReactNode}) {
  const [collapsed, setCollapsed] = useState(readPreference)
  function toggle() {
    setCollapsed(!collapsed)
    try { localStorage.setItem(preference, String(!collapsed)) } catch { /* In-memory preference only. */ }
  }
  const section = useAdminSection()
  const security = useRouterState({select: state => state.location.pathname.replace(/\/$/, '') === '/security'})
  const heading = security ? '账户安全' : props.user.role === 'support' ? '客服工作台' : section.name
  const selected = security ? undefined : section.id
  return <div className="shell staff-shell">
    <header className="staff-sidebar staff-desktop" data-collapsed={collapsed}>
      <StaffMenu {...props} selected={selected} collapsed={collapsed} onToggle={toggle}/>
    </header>
    <div className="page">
      <main className="container-wrap main-content">
        <div className="account-view">
          <header className="section-head staff-heading">
            <MobileMenu {...props} selected={selected}/>
            <h1>{heading}</h1>
            <button className="help-link" onClick={() => refresh()}><RefreshCw size={15} aria-hidden/>刷新</button>
          </header>
          {children}
        </div>
      </main>
      <footer className="container-wrap site-footer"><Legal/></footer>
    </div>
  </div>
}
