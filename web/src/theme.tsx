// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useId, useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react'
import { Check, Monitor, Moon, Sun } from 'lucide-react'
import { create } from 'zustand'
import './theme.css'

const choices = [
  {value: 'dark', label: '深色', Icon: Moon},
  {value: 'light', label: '浅色', Icon: Sun},
  {value: 'system', label: '跟随系统', Icon: Monitor},
] as const
type Theme = typeof choices[number]['value']
const storageKey = 'subkite.theme'

// Retain the preference across layout changes even when storage is unavailable.
const useTheme = create<Theme>(() => {
  try {
    const value = localStorage.getItem(storageKey)
    return value === 'light' || value === 'system' ? value : 'dark'
  } catch {
    return 'dark'
  }
})

function syncTheme(theme: Theme) {
  const light = window.matchMedia('(prefers-color-scheme: light)')
  const root = document.documentElement
  const meta = document.querySelector<HTMLMetaElement>('meta[name=theme-color]')
  function apply() {
    root.dataset.theme = theme === 'system' ? (light.matches ? 'light' : 'dark') : theme
    if (meta) meta.content = getComputedStyle(root).getPropertyValue('--bg').trim()
  }
  apply()
  if (theme !== 'system') return
  light.addEventListener('change', apply)
  return () => light.removeEventListener('change', apply)
}

export function ThemePicker({placement = 'header'}: {placement?: 'header' | 'sidebar'}) {
  const theme = useTheme()
  const selected = choices.findIndex(item => item.value === theme)
  const { Icon, label } = choices[selected]
  const [active, setActive] = useState<number | null>(null)
  const open = active !== null
  const trigger = useRef<HTMLButtonElement>(null)
  const menu = useRef<HTMLDivElement>(null)
  const id = useId()

  useLayoutEffect(() => syncTheme(theme), [theme])
  useLayoutEffect(() => {
    if (!open) return
    const button = trigger.current!
    const popup = menu.current!
    function align() {
      // Leave space at the left edge on narrow screens and in the sidebar.
      popup.style.right = Math.min(0, button.getBoundingClientRect().right - popup.offsetWidth - 12) + 'px'
    }
    function dismiss(event: Event) {
      const path = event.composedPath()
      if (!path.includes(button) && !path.includes(popup)) setActive(null)
    }
    align()
    window.addEventListener('resize', align)
    document.addEventListener('pointerdown', dismiss, true)
    document.addEventListener('focusin', dismiss)
    return () => {
      window.removeEventListener('resize', align)
      document.removeEventListener('pointerdown', dismiss, true)
      document.removeEventListener('focusin', dismiss)
    }
  }, [open])

  useLayoutEffect(() => {
    if (active !== null) menu.current?.querySelectorAll('button')[active].focus()
  }, [active])

  function close() {
    setActive(null)
    trigger.current?.focus()
  }

  function choose(value: Theme) {
    useTheme.setState(value)
    try { localStorage.setItem(storageKey, value) } catch { /* Keep the in-memory choice. */ }
    close()
  }

  function navigate(event: KeyboardEvent) {
    const {key} = event
    const count = choices.length
    if (key === 'ArrowDown') setActive(active === null ? 0 : (active + 1) % count)
    else if (key === 'ArrowUp') setActive(active === null ? count - 1 : (active + count - 1) % count)
    else if (!open) return
    else if (key === 'Home') setActive(0)
    else if (key === 'End') setActive(count - 1)
    else if (key === 'Escape' || key === 'Tab') close()
    else return
    if (key !== 'Tab') event.preventDefault()
  }

  return <div className="theme-picker" data-placement={placement} onKeyDown={navigate}>
    <button type="button" ref={trigger} className="theme-toggle" aria-label="外观主题" title={`外观主题（${label}）`}
      aria-haspopup="menu" aria-expanded={open} aria-controls={open ? id : undefined}
      onClick={() => setActive(open ? null : selected)}>
      <Icon size={18} strokeWidth={1.8} aria-hidden/>
    </button>
    {open && <div ref={menu} id={id} className="theme-menu" role="menu" aria-label="外观主题">
      {choices.map(({value, label, Icon}) =>
        <button key={value} type="button" role="menuitemradio" aria-checked={value === theme}
          tabIndex={-1} onClick={() => choose(value)}>
          <Icon size={16} aria-hidden/>{label}
          {value === theme && <Check size={15} strokeWidth={2.4} aria-hidden/>}
        </button>
      )}
    </div>}
  </div>
}
