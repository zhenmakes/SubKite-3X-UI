// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Fixed by the selected build. Roles and paths never switch an app's API surface.
export const adminEntry = import.meta.env.SUBKITE_ADMIN === true

export function allowedRole(role: string, admin = adminEntry) {
  return role === 'support' || role === (admin ? 'admin' : 'user')
}
