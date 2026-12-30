// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, test, type Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import type { Order } from '../src/api/client'
import { expectApi } from './api-check'
import { adminURL, userURL } from './portals'
import { goToAdminView } from './admin-nav'

function timeline(page: Page) {
  return page.getByRole('dialog').getByRole('region', {name: '订单进度'})
}

test('管理员赠送后订单进度自动更新，双方记录相同且不产生实收', async ({page, browser}) => {
  const email = process.env.SUBKITE_TEST_ADMIN_EMAIL
  const password = process.env.SUBKITE_TEST_ADMIN_PASSWORD
  test.skip(!email || !password, '隔离测试管理员未配置')
  const headers = {'X-Requested-With': 'XMLHttpRequest'}
  const data = {email: randomUUID() + '@example.test', password: randomUUID()}
  await expectApi('注册用户', page.request.post('/api/auth/register', {headers, data}))
  const {id} = await expectApi<Order>('创建订单', page.request.post('/api/orders', {
    headers, data: {kind: 'purchase', planId: 'duo', requestId: randomUUID()},
  }))
  await page.goto('/orders')
  await page.getByRole('button', {name: '详情'}).click()
  const events = timeline(page)
  await expect(events.getByText('订单已创建')).toBeVisible()
  const labels = ['模拟交付已完成', '管理员已赠送权益', '订单已创建']
  const context = await browser.newContext({baseURL: adminURL})
  try {
    const admin = await context.newPage()
    await expectApi('登录管理员', admin.request.post('/api/auth/login', {headers, data: {email, password}}))
    const totals = async () => {
      const summary = await admin.request.get('/api/admin/overview')
      expect(summary.ok()).toBe(true)
      const {revenueMinor, paidOrders} = await summary.json()
      return {revenueMinor, paidOrders}
    }
    const before = await totals()
    await admin.goto('/admin')
    await goToAdminView(admin, '订单管理')
    await admin.getByRole('searchbox').fill(id)
    const row = admin.getByRole('row').filter({hasText: id})
    await row.getByRole('button', {name: '赠送权益'}).press('Enter')
    const dialog = admin.getByRole('dialog')
    const reason = '赠送订单验收-' + randomUUID()
    await expect(dialog).toContainText(id)
    await expect(dialog.getByRole('combobox')).toHaveCount(0)
    const confirm = dialog.getByRole('button', {name: '确认赠送'})
    await dialog.getByLabel('操作原因').fill(reason)
    await expect(confirm).toBeDisabled()
    await dialog.getByRole('checkbox').check()
    await confirm.click()
    await expect(dialog).toContainText('已赠送权益')
    await dialog.getByRole('button', {name: '完成'}).click()
    await expect(row).toContainText('管理员赠送')
    await expect(row.getByRole('button', {name: '赠送权益'})).toHaveCount(0)
    await expect(events.locator('li span')).toHaveText(labels)
    await expect(events.locator('time').first()).toHaveText(/\d{2}:\d{2}:\d{2}$/)
    await expect(page.getByRole('dialog')).not.toContainText(reason)
    expect(await totals()).toEqual(before)
    await row.getByRole('button', {name: '查看进度'}).press('Enter')
    await expect(timeline(admin).locator('li span')).toHaveText(labels)
    await admin.keyboard.press('Escape')
    await goToAdminView(admin, '审计日志')
    await admin.getByRole('searchbox').fill(reason)
    await expect(admin.getByRole('row').filter({hasText: reason})).toHaveCount(1)
  } finally {
    await context.close()
  }
})

test('订单进度空态与错误可恢复，游标分页保留前页，用户和管理员记录隔离', async ({page}) => {
  const createdAt = '2026-12-01T03:04:05Z'
  const order: Order = {
    id: 'example', kind: 'purchase', status: 'delivered', planName: '测试套餐', currency: 'CNY',
    amountMinor: '1000', createdAt, payBefore: '', reviewPending: 0, reviewReturned: 1, subscriptionId: 'sample', lines: [],
  }
  const before = '9007199254740999'
  let phase: 'error' | 'empty' | 'ready' = 'error'
  let failed = false
  const kinds = ['payment.returned', 'payment.checking', 'payment.review', 'delivery.delivered',
    'delivery.failed', 'delivery.retry', 'delivery.partial', 'unknown.private']
  const items = Array.from({length: 30}, (_, i) => ({kind: kinds[i % kinds.length], createdAt}))
  await page.route(url => url.pathname.startsWith('/api/'), route => {
    const {origin, pathname, searchParams} = new URL(route.request().url())
    const json = (data: unknown, status = 200) => route.fulfill({json: data, status})
    if (pathname === '/api/site') return json({siteName: 'SubKite', registrationEnabled: true})
    const role = origin === adminURL ? 'admin' : 'user'
    if (pathname === '/api/me') return json({id: role, role, email: role + '@example.test'})
    expect(origin).toBe(pathname === '/api/setup' || pathname.startsWith('/api/admin/') ? adminURL : userURL)
    if (pathname === '/api/setup') return json({initialized: true, database: 'sqlite'})
    if (pathname === '/api/notifications/unread') return json({unreadCount: 0})
    if (pathname === '/api/admin/overview') return json({
      database: 'sqlite', users: 1, disabledUsers: 0, activeSubscriptions: 1, activePlans: 1, orders: 1,
      paidOrders: 1, attentionOrders: 0, revenueMinor: '1000',
    })
    if (pathname === '/api/orders' || pathname === '/api/admin/orders') return json([order])
    if (pathname === '/api/orders/example') return json(order)
    if (pathname === '/api/admin/orders/example/events') {
      return json({items: [{kind: 'order.cancelled', createdAt}], nextBefore: ''})
    }
    if (pathname === '/api/orders/example/events') {
      if (phase === 'error') return json({code: 'unavailable', message: '暂时无法读取进度'}, 503)
      if (phase === 'empty') return json({items: [], nextBefore: ''})
      if (searchParams.has('before')) {
        expect(searchParams.get('before')).toBe(before)
        if (!failed) {
          failed = true
          return json({code: 'unavailable', message: '加载失败'}, 503)
        }
        return json({items: [{kind: 'order.created', createdAt}], nextBefore: ''})
      }
      return json({items, nextBefore: before})
    }
    return json([])
  })
  await page.goto('/orders')
  await page.getByRole('button', {name: '详情'}).click()
  const events = timeline(page)
  const retry = events.getByRole('button', {name: '重试'})
  await expect(events.getByRole('alert')).toContainText('暂时无法读取进度')
  phase = 'empty'
  await retry.click()
  await expect(events.getByText('暂无进度记录')).toBeVisible()
  phase = 'ready'
  await events.getByRole('button', {name: '刷新订单进度'}).press('Enter')
  const rows = events.getByRole('listitem')
  await expect(rows).toHaveCount(30)
  await expect(rows.first()).toContainText('已登记退回')
  await expect(events).not.toContainText('unknown.private')
  await page.setViewportSize({width: 320, height: 780})
  const more = events.getByRole('button', {name: '加载更早记录'})
  await more.click()
  await expect(retry).toBeVisible()
  await expect(rows).toHaveCount(30)
  await retry.click()
  await expect(rows).toHaveCount(31)
  await expect(rows.last()).toContainText('订单已创建')
  await expect(rows.last()).toBeFocused()
  await expect(more).toHaveCount(0)
  expect(await page.getByRole('dialog').evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await page.keyboard.press('Escape')
  await expect(page.getByRole('link', {name: '订单管理'})).toHaveCount(0)
  await page.goto(adminURL + '/admin')
  await goToAdminView(page, '订单管理')
  await page.getByRole('button', {name: '查看进度'}).click()
  await expect(rows).toHaveCount(1)
  await expect(rows.first()).toContainText('订单已取消')
})
