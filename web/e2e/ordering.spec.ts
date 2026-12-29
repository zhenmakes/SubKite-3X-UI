// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.


import {expect, test} from '@playwright/test'
import type {Plan} from '../src/api/client'

test('下单时遇到暂停后同步入口，保留已有订阅的下载，恢复后可继续购买', async ({page}) => {
  const plan: Plan = {
    id: 'sample', revision: '1', name: '演示套餐', priceMinor: '2000', currency: 'CNY',
    days: 30, quotaBytes: '1073741824', topupBytes: '1073741824', topupMinor: '300', lines: ['演示线路'],
  }
  let paused = false, attempts = 0
  await page.route('/api/**', route => {
    const request = route.request()
    const {pathname} = new URL(request.url())
    const json = (data: unknown, status = 200) => route.fulfill({json:data, status})
    if (pathname === '/api/setup') return json({initialized: true, database: 'sqlite'})
    if (pathname === '/api/me') return json({id: 'member', role: 'user', email: 'buyer@example.test'})
    if (pathname === '/api/site') return json({siteName: 'SubKite', registrationEnabled: true, logoUrl: '', orderingPaused: paused})
    if (pathname === '/api/plans') return json([plan])
    if (pathname === '/api/notifications/unread') return json({unreadCount: 0})
    if (pathname === '/api/orders' && request.method() === 'POST') {
      paused = true
      attempts++
      return json({code: 'ordering_paused', message: '已暂停下单'}, 409)
    }
    if (pathname === '/api/subscriptions') return json([{
      id: 'target', planId: plan.id, planName: plan.name, status: 'active', version: 1, hasLink: false, linkRevision: '0',
      expiresAt: '2035-12-01T10:00:00Z', updatedAt: '2026-10-01T12:00:00Z', totalBytes: plan.quotaBytes, usedBytes: '0',
      usageReview: false, usageStale: false, usageCounters: [], lines: [{code: 'demo', name: '演示线路', status: 'ready'}],
    }])
    return json({}, 404)
  })
  const button = (name: string) => page.getByRole('button', {name, exact:true})
  await page.goto('/')
  await button('立即订阅').click()
  await button('提交订单').click()
  await expect(page.getByRole('dialog', {name: '暂停下单'})).toBeVisible()
  await button('知道了').click()
  await expect(button('暂停下单')).toBeDisabled()
  await page.setViewportSize({width: 360, height: 740})
  await page.goto('/subscriptions')
  await expect(page.getByText(/本站已暂停新购/)).toBeVisible()
  await expect(button('加购流量')).toHaveCount(0)
  await expect(button('续费')).toHaveCount(0)
  await expect(button('获取订阅链接')).toBeEnabled()
  expect(attempts).toBe(1)
  paused = false
  await page.reload()
  await expect(button('加购流量')).toBeEnabled()
  await expect(button('续费')).toBeEnabled()
  await page.goto('/')
  await expect(button('立即订阅')).toBeEnabled()
})
