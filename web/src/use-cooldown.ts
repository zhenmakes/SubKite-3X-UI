// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useEffect, useState } from 'react'

// Measure elapsed wall time so a backgrounded tab never adds another minute.
export function useCooldown() {
  const [until, setUntil] = useState(0)
  const [remaining, setRemaining] = useState(0)
  useEffect(() => {
    if (!until) return
    const timer = window.setInterval(() => {
      const seconds = Math.ceil((until - Date.now()) / 1000)
      setRemaining(Math.max(0, seconds))
      if (seconds <= 0) window.clearInterval(timer)
    }, 500)
    return () => window.clearInterval(timer)
  }, [until])
  return {remaining, start() {
    setUntil(Date.now() + 60_000)
    setRemaining(60)
  }}
}
