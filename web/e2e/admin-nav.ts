// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, type Page } from '@playwright/test'

function compact(page: Page) {
  return (page.viewportSize()?.width ?? Infinity) <= 880
}

export async function openAdminMenu(page: Page) {
  if (compact(page)) {
    await page.getByRole('button', {name: '打开导航菜单', exact: true}).click()
    await expect(page.getByRole('dialog')).toBeVisible()
  }
  const nav = page.getByRole('navigation', {name: '主导航'})
  await expect(nav).toBeVisible()
  return nav
}

export async function goToAdminView(page: Page, name: string, keyboard = false) {
  const nav = await openAdminMenu(page)
  const link = nav.getByRole('link', {name, exact: true})
  if (keyboard) await link.press('Enter')
  else await link.click()
  if (compact(page)) await expect(page.getByRole('dialog')).toBeHidden()
  else await expect(link).toHaveAttribute('aria-current', 'page')
  await expect(page.getByRole('heading', {level: 1, name, exact: true})).toBeVisible()
}
