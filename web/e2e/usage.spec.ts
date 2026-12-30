// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, test, type Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import type { Order, Subscription, UsageInput } from '../src/api/client'
import { expectApi } from './api-check'
import { adminURL, userURL } from './portals'
import { goToAdminView } from './admin-nav'

function button(page: Page, name: string) {
  return page.getByRole('button', {name, exact: true})
}

test('管理员模拟累计流量采集，回退整批不计，耗尽提醒后加购保留读数', async ({page, browser}) => {
  const email = process.env.SUBKITE_TEST_ADMIN_EMAIL
  const password = process.env.SUBKITE_TEST_ADMIN_PASSWORD
  test.skip(!email || !password, '隔离测试管理员未配置')
  const headers = {'X-Requested-With': 'XMLHttpRequest'}
  await expectApi('登录管理员', page.request.post(adminURL + '/api/auth/login', {headers, data: {email, password}}))
  const customer = await browser.newContext({baseURL: userURL})
  try {
    const buyer = await customer.newPage()
    const data = {email: randomUUID() + '@example.test', password: randomUUID()}
    await expectApi('注册用户', buyer.request.post('/api/auth/register', {headers, data}))
    const {id} = await expectApi<Order>('创建订单', buyer.request.post('/api/orders', {
      headers, data: {kind: 'purchase', planId: 'duo', requestId: randomUUID()},
    }))
    const {subscriptionId} = await expectApi<Order>('模拟付款', buyer.request.post('/api/orders/' + id + '/pay', {headers}))
    const current = async () => {
      const rows = await expectApi<Subscription[]>('查询订阅', buyer.request.get('/api/subscriptions'))
      return rows.find(s => s.id === subscriptionId)!
    }
    await expect.poll(async () => (await current())?.status).toBe('active')
    const initial = await current()
    expect(initial.lines.length).toBeGreaterThanOrEqual(2)
    await buyer.goto('/subscriptions')
    await expect(buyer.getByText('模拟用量尚未采集')).toBeVisible()
    await expect(button(buyer, '录入用量')).toHaveCount(0)
    await page.goto(adminURL + '/admin')
    await goToAdminView(page, '订阅管理')
    await page.getByRole('searchbox').fill(subscriptionId)
    const row = page.getByRole('row').filter({hasText: subscriptionId})
    const open = () => row.getByRole('button', {name: '录入用量'}).click()
    const dialog = page.getByRole('dialog')
    const counter = (index: number) => dialog.getByRole('textbox', {name: initial.lines[index].name + ' 累计用量', exact: true})
    const reason = '登记模拟读数-' + randomUUID()
    const submit = async (review = false) => {
      await dialog.getByRole('textbox', {name: '操作原因'}).fill(reason)
      await dialog.getByRole('button', {name: review ? '确认记录回退' : '确认录入'}).click()
      await expect(dialog.getByRole('heading', {name: review ? '计数回退，待核对' : '用量已更新'})).toBeVisible()
      await dialog.getByRole('button', {name: '完成'}).click()
      await expect(dialog).toBeHidden()
    }
    await open()
    await counter(0).fill('0.5')
    await expect(dialog.getByText(/本次新增/)).toContainText('536870912 字节')
    await submit()
    const accepted = await current()
    expect(accepted.usedBytes).toBe('536870912')
    expect(accepted.usageAt).not.toBe('')
    await open()
    await expect(counter(0)).toHaveValue('0.5')
    await counter(0).fill('0')
    await counter(1).fill('1')
    await expect(dialog.getByText(/本次新增/)).toContainText('0 字节')
    await submit(true)
    const review = await current()
    expect(review).toMatchObject({usageReview: true, usageAt: accepted.usageAt, usedBytes: accepted.usedBytes,
      usageCounters: accepted.usageCounters})
    await buyer.reload()
    await expect(buyer.getByRole('alert')).toContainText('计数回退')
    await expect(buyer.getByText('0.5 GiB', {exact: true})).toBeVisible()
    await open()
    await dialog.getByRole('button', {name: '字节'}).click()
    await expect(counter(0)).toHaveValue(accepted.usedBytes)
    await expect(counter(1)).toHaveValue('0')
    await counter(1).fill(String(BigInt(initial.totalBytes) - BigInt(accepted.usedBytes)))
    await submit()
    const exhausted = await current()
    expect(exhausted).toMatchObject({usageReview: false, usedBytes: initial.totalBytes, status: 'exhausted'})
    await buyer.getByRole('link', {name: /站内通知/}).click()
    const notice = buyer.getByRole('article', {name: '订阅流量已用尽'})
    await notice.getByRole('link', {name: '查看订阅'}).click()
    await expect(buyer.getByRole('meter')).toHaveAttribute('aria-valuenow', '100')
    await expect(button(buyer, '获取订阅链接')).toHaveCount(0)
    await button(buyer, '加购流量').click()
    await button(buyer, '提交订单').click()
    await button(buyer, '模拟支付').click()
    await buyer.getByRole('link', {name: '查看我的订阅'}).click()
    await expect(button(buyer, '获取订阅链接')).toBeVisible()
    expect(await current()).toMatchObject({status: 'active', usedBytes: initial.totalBytes, usageCounters: exhausted.usageCounters})
    await goToAdminView(page, '审计日志')
    await page.getByRole('searchbox').fill(reason)
    const audit = page.getByRole('row').filter({hasText: reason})
    await expect(audit.getByText('模拟计数回退')).toHaveCount(1)
    await expect(audit.getByText('计入模拟用量')).toHaveCount(2)
  } finally {
    await customer.close()
  }
})

test('模拟计量精确回填，按原参数重试，冲突后核对，未交付和暂停订阅无法操作', async ({page}) => {
  const usageAt = '2026-11-01T12:05:15Z'
  const amount = '9007199254740993'
  const sub: Subscription = {
    id: 'target', planName: '模拟额度', planId: 'test', status: 'active', version: 3, hasLink: false, linkRevision: '0',
    expiresAt: '2035-12-01T10:00:00Z', updatedAt: usageAt, totalBytes: '9907199254740993', usedBytes: amount,
    usageAt, usageCheckedAt: '2026-11-02T12:05:15Z', usageReview: true, usageStale: true,
    usageCounters: [{code: 'A', bytes: amount}, {code: 'B', bytes: '0'}],
    lines: [{code: 'A', name: 'W'.repeat(48), status: 'ready'}, {code: 'B', name: '次线路', status: 'ready'}],
  }
  const reports: UsageInput[] = []
  await page.route(url => url.pathname.startsWith('/api/'), route => {
    const request = route.request()
    const {origin, pathname: path} = new URL(request.url())
    const json = (data: unknown, status = 200) => route.fulfill({json: data, status})
    if (path === '/api/site') return json({siteName: 'SubKite', registrationEnabled: true})
    const role = origin === adminURL ? 'admin' : 'user'
    if (path === '/api/me') return json({id: role, role, email: role + '@example.test'})
    expect(origin).toBe(path === '/api/setup' || path.startsWith('/api/admin/') ? adminURL : userURL)
    if (path === '/api/setup') return json({initialized: true, database: 'sqlite'})
    if (path === '/api/notifications/unread') return json({unreadCount: 0})
    if (path === '/api/admin/overview') return json({
      database: 'sqlite', users: 1, disabledUsers: 0, activeSubscriptions: 1, activePlans: 1, orders: 1,
      paidOrders: 1, attentionOrders: 0, revenueMinor: '1000',
    })
    if (path === '/api/subscriptions') return json([sub])
    if (path === '/api/admin/subscriptions') return json([
      sub, {...sub, id: 'paused', status: 'paused'}, {...sub, id: 'expired', status: 'expired'},
      {...sub, id: 'offline', lines: [{...sub.lines[0], status: 'failed'}]},
    ])
    if (path === '/api/admin/subscriptions/target/usage') {
      reports.push(request.postDataJSON())
      if (reports.length === 1) return route.abort()
      if (reports.length === 2) {
        sub.version++
        sub.usageCounters[0].bytes = sub.usedBytes = String(BigInt(amount) + 2n)
        return json({code: 'usage_conflict', message: '已有更新样本'}, 409)
      }
      return json({...sub, usageReview: false})
    }
    return json([])
  })
  await page.goto('/subscriptions')
  await expect(page.getByText(/可信采集时间/)).toBeVisible()
  await expect(page.getByText(/超过 24 小时未更新/)).toBeVisible()
  await expect(page.getByText(/计数回退/)).toBeVisible()
  await expect(page.getByTitle(amount + ' 字节')).toBeVisible()
  for (const width of [1440, 930, 768, 390, 320]) {
    await page.setViewportSize({width, height: 840})
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), '宽度 ' + width).toBe(true)
  }
  await expect(page.getByRole('link', {name: '订阅管理'})).toHaveCount(0)
  await page.goto(adminURL + '/admin')
  await goToAdminView(page, '订阅管理')
  const open = button(page, '录入用量')
  await expect(open).toHaveCount(1)
  await open.press('Enter')
  const dialog = page.getByRole('dialog')
  const first = dialog.getByRole('textbox', {name: sub.lines[0].name + ' 累计用量'})
  const second = dialog.getByRole('textbox', {name: '次线路 累计用量'})
  await expect(first).toHaveValue(amount)
  await dialog.getByRole('button', {name: 'GiB'}).click()
  await dialog.getByRole('button', {name: '字节'}).click()
  await expect(first).toHaveValue(amount)
  await dialog.getByRole('textbox', {name: '操作原因'}).fill('验收模拟流量')
  const confirm = dialog.getByRole('button', {name: '确认录入'})
  await second.fill('0.1')
  await expect(confirm).toBeDisabled()
  await second.fill('1')
  await expect(dialog.getByText(/本次新增/)).toContainText('1 字节')
  expect(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await confirm.click()
  await expect(dialog.getByText(/沿用原采集时间/)).toBeVisible()
  await confirm.click()
  await expect(dialog.getByText(/核对最新读数/)).toBeVisible()
  await expect(confirm).toBeDisabled()
  expect(reports[0]).toEqual(reports[1])
  expect(reports[0]).toMatchObject({version: 3, counters: [{code: 'A', bytes: amount}, {code: 'B', bytes: '1'}]})
  await dialog.getByRole('button', {name: '返回列表'}).click()
  await open.click()
  await expect(first).toHaveValue(sub.usedBytes)
  await dialog.getByRole('textbox', {name: '操作原因'}).fill('复核读数')
  await confirm.click()
  await expect(dialog.getByRole('heading', {name: '用量已更新'})).toBeVisible()
  expect(reports[2].version).toBe(4)
  expect(reports[2].requestId).not.toBe(reports[1].requestId)
})
