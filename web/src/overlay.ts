// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { create } from 'zustand'
import type { Plan, Subscription } from './api/client'
import type { Gateway } from './checkout'
import type { Months } from './billing'

export type PurchaseIntent = {
  plan: Plan
  months?: Months
  subscription?: Subscription
  kind: 'renew' | 'purchase' | 'topup'
}

type Overlay =
  | { view: 'auth'; mode: 'login' | 'register'; plan?: Plan; months?: Months }
  | { view: 'confirm'; intent: PurchaseIntent }
  | { view: 'order'; id: string; gateway?: Gateway }

export const useOverlay = create<{ overlay: Overlay | null }>(() => ({ overlay: null }))
export const show = (overlay: Overlay) => useOverlay.setState({ overlay })
export const hide = () => useOverlay.setState({ overlay: null })
