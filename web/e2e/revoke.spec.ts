// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, test, type Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import type { Subscription } from '../src/api/client'

const button = (page: Page, name: string) => page.getByRole('button', {name, exact: true})

async function confirm(page: Page, name: string, password: string) {
  const dialog = page.getByRole('dialog')
  try { await dialog.getByLabel('验证登录密码').fill(password) }
  catch { throw new Error('验证密码输入框不可用') }
  await dialog.getByRole('button', {name, exact: true}).click()
}

// Only return a status. Never print an address or response body in test output.
async function status(page: Page, address: string) {
  return page.evaluate(async value => {
    try {
      const url = new URL(value)
      if (url.origin !== location.origin || !url.pathname.startsWith('/sub/')) return 0
      return (await fetch(url, {credentials: 'omit', cache: 'no-store', redirect: 'error'})).status
    } catch { return 0 }
  }, address)
}

test('撤销订阅链接需本人确认，过期操作不撤销新链接，撤销后可重新签发', async ({page}) => {
  const headers = {'X-Requested-With': 'XMLHttpRequest'}
  const password = randomUUID()
  const data = {email: randomUUID() + '@example.test', password}
  expect((await page.request.post('/api/auth/register', {headers, data})).ok()).toBe(true)
  const order = await page.request.post('/api/orders', {headers, data: {kind: 'purchase', planId: 'duo', requestId: randomUUID()}})
  expect(order.ok()).toBe(true)
  const payment = await page.request.post('/api/orders/' + (await order.json()).id + '/pay', {headers})
  expect(payment.ok()).toBe(true)
  const {subscriptionId} = await payment.json()
  const current = async () => {
    const rows: Subscription[] = await (await page.request.get('/api/subscriptions')).json()
    return rows.find(row => row.id === subscriptionId)!
  }
  await expect.poll(async () => (await current())?.status).toBe('active')
  const initial = await current()
  const dialog = page.getByRole('dialog')
  const issue = async (tab: Page, name: string) => {
    await button(tab, name).click()
    await confirm(tab, name, password)
    const address = await tab.getByRole('dialog').getByRole('textbox', {name: '订阅链接'}).inputValue()
    await button(tab, '关闭').click()
    return address
  }
  await page.goto('/subscriptions')
  await expect(button(page, '撤销订阅链接')).toHaveCount(0)
  const original = await issue(page, '获取订阅链接')
  expect(await status(page, original)).toBe(200)
  await button(page, '撤销订阅链接').click()
  await expect(dialog.getByText(/历史链接立即失效/)).toContainText('订阅权益保留，不生成新链接')
  await expect(button(page, '确认撤销')).toBeDisabled()
  await button(page, '取消').click()
  await expect(dialog).toBeHidden()
  expect(await status(page, original)).toBe(200)

  await button(page, '撤销订阅链接').press('Enter')
  await confirm(page, '确认撤销', randomUUID())
  await expect(dialog.getByText('登录密码不正确，请重新输入。')).toBeVisible()
  await expect(button(page, '确认撤销')).toBeDisabled()
  expect(await status(page, original)).toBe(200)
  const other = await page.context().newPage()
  await other.goto('/subscriptions')
  const replacement = await issue(other, '重置订阅链接')
  await other.close()
  await page.bringToFront()
  expect([401, 403, 404, 410]).toContain(await status(page, original))
  const synced = page.waitForResponse(r => new URL(r.url()).pathname === '/api/subscriptions' && r.ok())
  await confirm(page, '确认撤销', password)
  await expect(dialog.getByText(/订阅链接状态已变更/)).toBeVisible()
  await expect(button(page, '确认撤销')).toHaveCount(0)
  await synced
  await button(page, '返回我的订阅').click()
  expect(await status(page, replacement)).toBe(200)

  await button(page, '撤销订阅链接').click()
  await confirm(page, '确认撤销', password)
  await expect(dialog.getByRole('heading', {name: '订阅链接已撤销'})).toBeVisible()
  await expect(dialog.getByRole('textbox')).toHaveCount(0)
  await button(page, '完成').click()
  await expect(button(page, '获取订阅链接')).toBeEnabled()
  await expect(button(page, '撤销订阅链接')).toHaveCount(0)
  expect([401, 403, 404, 410]).toContain(await status(page, replacement))
  expect(await current()).toMatchObject({hasLink: false, status: 'active', totalBytes: initial.totalBytes, expiresAt: initial.expiresAt})
  await page.getByRole('link', {name: /站内通知/}).click()
  await page.getByRole('article', {name: '订阅链接已撤销'}).getByRole('link', {name: '查看订阅'}).click()
  const next = await issue(page, '获取订阅链接')
  expect(next !== original && next !== replacement).toBe(true)
  expect(await status(page, next)).toBe(200)
  expect([401, 403, 404, 410]).toContain(await status(page, replacement))
})

test('链接版本原样提交，暂停、用尽或过期仍能撤销且冲突不重试', async ({page}) => {
  const linkRevision = '9007199254740993'
  const subscriptions: Subscription[] = ['paused', 'exhausted', 'expired', 'active'].map(status => ({
    id: status, status, planName: '演示套餐', planId: 'demo', linkRevision, hasLink: true, version: 2,
    expiresAt: '2026-09-01T00:00:00Z', updatedAt: '2026-08-01T00:00:00Z', usedBytes: '0', totalBytes: '1073741824',
    usageAt: '', usageCheckedAt: '', usageCounters: [], usageReview: false, usageStale: false, lines: [],
  }))
  const attempts: unknown[] = []
  await page.route('/api/**', route => {
    const request = route.request()
    const {pathname} = new URL(request.url())
    const json = (data: unknown, status = 200) => route.fulfill({json: data, status})
    if (pathname === '/api/setup') return json({initialized: true, database: 'sqlite'})
    if (pathname === '/api/me') return json({id: 'demo', role: 'user', email: 'buyer@example.test'})
    if (pathname === '/api/site') return json({siteName: 'SubKite', registrationEnabled: true, logoUrl: '', orderingPaused: true})
    if (pathname === '/api/plans') return json([])
    if (pathname === '/api/notifications/unread') return json({unreadCount: 0})
    if (pathname === '/api/subscriptions') return json(subscriptions)
    if (request.method() === 'POST') {
      attempts.push([pathname, request.postDataJSON().linkRevision])
      if (attempts.length === 1) return json({code: 'wrong_password', message: '当前密码不正确'}, 401)
      if (pathname.endsWith('/link')) {
        subscriptions[3].hasLink = false
        return json({code: 'link_conflict', message: '链接状态已变更'}, 409)
      }
      const target = subscriptions.find(sub => pathname === '/api/subscriptions/' + sub.id + '/link/revoke')
      if (target) {
        target.hasLink = false
        return json({message: '订阅链接已撤销'})
      }
    }
    return json({}, 404)
  })
  await page.setViewportSize({width: 320, height: 720})
  await page.goto('/subscriptions')
  await expect(button(page, '撤销订阅链接')).toHaveCount(4)
  await expect(button(page, '重置订阅链接')).toHaveCount(1)
  await button(page, '重置订阅链接').click()
  await confirm(page, '重置订阅链接', randomUUID())
  await expect(page.getByText('登录密码不正确，请重新输入。')).toBeVisible()
  await confirm(page, '重置订阅链接', randomUUID())
  await expect(page.getByText(/订阅链接状态已变更/)).toBeVisible()
  await button(page, '返回我的订阅').click()
  await expect(button(page, '获取订阅链接')).toBeEnabled()
  for (const sub of subscriptions.slice(0, 3)) {
    const revoke = page.locator('#subscription-' + sub.id).getByRole('button', {name: '撤销订阅链接'})
    await revoke.click()
    await confirm(page, '确认撤销', randomUUID())
    await button(page, '完成').click()
    await expect(revoke).toHaveCount(0)
  }
  expect(attempts).toEqual(['active/link', 'active/link', 'paused/link/revoke', 'exhausted/link/revoke', 'expired/link/revoke']
    .map(path => ['/api/subscriptions/' + path, linkRevision]))
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
})
