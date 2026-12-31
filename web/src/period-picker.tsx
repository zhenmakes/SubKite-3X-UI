// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { useId } from 'react'
import type { Model } from './api/client'
import { periodName, type Months } from './billing'

export function PeriodPicker({periods, value, choose, disabled}: {
  periods: Model['BillingPeriods']; value: Months; choose: (months: Months) => void; disabled?: boolean
}) {
  const group = useId()
  return <fieldset className="period-picker" disabled={disabled}>
    <legend className="sr-only">计费周期</legend>
    {periods.map(({months}) => <label key={months}>
      <input type="radio" className="sr-only" name={group} value={months} checked={value === months}
        onChange={() => choose(months)}/>
      <span>{periodName[months]}</span>
    </label>)}
  </fieldset>
}
