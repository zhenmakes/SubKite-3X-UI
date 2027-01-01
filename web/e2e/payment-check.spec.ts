// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, test } from '@playwright/test'
import type { Order } from '../src/api/client'
import { adminURL } from './portals'

test('管理员可筛选待人工核实的自动查单，查询异常不冒充收款或异常回执', async ({page}) => {
  const lastAt = '2026-12-01T03:04:05Z'
  const nextAt = '2026-12-01T03:09:05Z'
  const order: Order = {
    id: 'waiting', kind: 'purchase', status: 'pending', ownerId: 'member', planName: '季度套餐', currency: 'CNY',
    amountMinor: '1000', createdAt: lastAt, payBefore: nextAt, reviewPending: 0, reviewReturned: 0,
    subscriptionId: '', lines: [], stripeAttempt: true, paymentCheck: {state: 'retrying', attempts: 2, lastAt, nextAt},
  }
  const attention: Order = {...order, id: 'unknown', status: 'expired', stripeAttempt: false, alipayAttempt: true,
    paymentCheck: {state: 'attention', attempts: 5, lastAt}}
  await page.route(url => url.pathname.startsWith('/api/'), route => {
    const path = new URL(route.request().url()).pathname
    const json = (data: unknown) => route.fulfill({json: data})
    if (path === '/api/site') return json({siteName: 'SubKite', registrationEnabled: true})
    if (path === '/api/setup') return json({initialized: true, database: 'sqlite'})
    if (path === '/api/me') return json({id: 'admin', role: 'admin', email: 'admin@example.test'})
    if (path === '/api/admin/orders') return json([order, attention])
    if (path.endsWith('/events')) return json({items: [], nextBefore: ''})
    return json([])
  })
  await page.goto(adminURL + '/admin?view=orders')
  const filter = page.getByRole('button', {name: '待人工核实 · 1'})
  const progress = page.getByRole('button', {name: '查看进度'})
  const dialog = page.getByRole('dialog')
  await expect(progress).toHaveCount(2)
  await progress.first().click()
  await expect(dialog).toContainText('查单异常，等待重试 · 2 次')
  await expect(dialog).toContainText('最近查单')
  await expect(dialog).toContainText('预计下次查单')
  await page.keyboard.press('Escape')
  await filter.press('Enter')
  await expect(filter).toHaveAttribute('aria-pressed', 'true')
  await expect(progress).toHaveCount(1)
  await expect(page.getByRole('button', {name: /赠送权益|查看核对/})).toHaveCount(0)
  await page.setViewportSize({width: 320, height: 780})
  await page.emulateMedia({colorScheme: 'dark'})
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await progress.click()
  await expect(dialog).toContainText('查单异常，待人工核实 · 5 次')
  await expect(dialog).not.toContainText('预计下次查单')
  await expect(dialog.getByRole('alert')).toContainText('核实前请勿要求用户再次付款')
  await expect(dialog).not.toContainText('已入账')
  expect(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await page.keyboard.press('Escape')
  await filter.click()
  await expect(progress).toHaveCount(2)
})
