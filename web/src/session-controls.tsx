// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useMutation } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { LogOut, ShieldCheck } from 'lucide-react'
import { operations, setSession, type User } from './api/client'
import { Failure } from './ui'

export function SessionControls({user, onLogout, denied}: {user: User; onLogout?: () => void; denied?: boolean}) {
  const logout = useMutation({
    mutationFn: operations.logout,
    onSuccess: () => { onLogout?.(); return setSession(null) },
  })
  return <>
    {!denied && <Link to="/security" className="account-shortcut" title="账户安全" aria-label="账户安全">
      <span className="avatar">{user.email.slice(0,1).toUpperCase()}<ShieldCheck size={14} aria-hidden/></span>
      <span className="account-identity">
        <span className="account-name" title={user.email}>{user.email}</span>
        <span className="account-caption">账户安全</span>
      </span>
    </Link>}
    <button className="logout" title="退出登录" aria-label="退出登录" disabled={logout.isPending} onClick={() => logout.mutate()}><LogOut size={16}/>{denied && '退出登录'}</button>
    {logout.error && <div className="logout-error"><Failure error={logout.error}/></div>}
  </>
}
