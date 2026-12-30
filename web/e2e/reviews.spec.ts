// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, test, type Page } from '@playwright/test'
import type { Order, PaymentReview } from '../src/api/client'
import { adminURL, userURL } from './portals'
import { goToAdminView } from './admin-nav'

const createdAt = '2026-12-01T01:02:03Z'
const order: Order = {
  id: 'example-order-1', kind: 'purchase', status: 'delivered', planName: '演示套餐',
  currency: 'CNY', amountMinor: '2550', createdAt, payBefore: '', subscriptionId: 'sub-1',
  reviewPending: 1, reviewReturned: 2, lines: [],
}
const returned: Order = {...order, id: 'example-returned', status: 'returned', subscriptionId: '', reviewPending: 0}

function button(page: Page, name: string) {
  return page.getByRole('button', {name, exact: true})
}

async function mockSite(page: Page, role: 'admin' | 'user' | 'support') {
  const origin = role === 'user' ? userURL : adminURL
  await page.route(origin + '/api/**', route => {
    const path = new URL(route.request().url()).pathname
    const json = (data: unknown) => route.fulfill({json: data})
    if (path === '/api/site') return json({siteName: 'SubKite', registrationEnabled: true})
    if (path === '/api/me') return json({id: role, role, email: role + '@example.test'})
    expect(origin).toBe(path === '/api/setup' || path.startsWith('/api/admin/') ? adminURL : userURL)
    if (path === '/api/setup') return json({initialized: true, database: 'sqlite'})
    if (path === '/api/notifications/unread') return json({unreadCount: 1})
    if (path === '/api/notifications') return json({items: [{
      id: '4', resourceId: order.id, kind: 'payment.returned', label: order.planName, createdAt, read: false,
    }], nextBefore: '', unreadCount: 1})
    if (path === '/api/admin/overview') return json({
      database: 'sqlite', users: 1, disabledUsers: 0, activeSubscriptions: 1, activePlans: 1, orders: 2,
      paidOrders: 1, attentionOrders: 1, revenueMinor: order.amountMinor,
    })
    if (path === '/api/orders' || path === '/api/admin/orders') return json([order, returned])
    if (path === '/api/orders/' + order.id) return json(order)
    if (path === '/api/orders/' + returned.id) return json(returned)
    if (path.endsWith('/events')) return json({items: [], nextBefore: ''})
    if (path === '/api/admin/tickets') return json({items: [], nextBefore: '', waitingCount: 0})
    return json([])
  })
}

test('付款核对按完整订单号筛选和游标加载，登记退回须先核对，冲突禁止覆盖', async ({page}) => {
  await mockSite(page, 'admin')
  const rows: PaymentReview[] = Array.from({length: 21}, (_, i) => ({
    id: String(9007199254741999n - BigInt(i)), orderId: i ? 'other-' + i : order.id, planName: order.planName,
    code: i === 0 ? 'amount' : i === 1 ? 'currency' : 'duplicate', state: 'open', revision: 2,
    expectedMinor: '2550', receivedMinor: i ? '2550' : '2549', expectedCurrency: 'CNY',
    receivedCurrency: i === 1 ? 'USD' : 'CNY', createdAt, updatedAt: createdAt,
  }))
  const posts: unknown[] = []
  await page.route(url => url.origin === adminURL && url.pathname.startsWith('/api/admin/payment-reviews'), route => {
    const request = route.request()
    const {pathname, searchParams} = new URL(request.url())
    if (request.method() === 'GET') {
      const before = searchParams.get('before')
      const state = searchParams.get('state')
      const id = searchParams.get('orderId')
      if (before) expect(before).toBe(rows[19].id)
      const filtered = rows.filter(row => (!state || row.state === state) && (!id || row.orderId === id)
        && (!before || BigInt(row.id) < BigInt(before)))
      return route.fulfill({json: {
        items: filtered.slice(0, 20), pendingCount: rows.filter(row => row.state !== 'returned').length,
        nextBefore: filtered.length > 20 ? filtered[19].id : '',
      }})
    }
    const item = rows.find(row => pathname.endsWith('/' + row.id))!
    const input = request.postDataJSON()
    posts.push(input)
    expect(input.revision).toBe(item.revision)
    item.revision++
    item.state = input.action === 'start' ? 'checking' : 'returned'
    item.updatedAt = '2026-12-02T12:05:15Z'
    if (item === rows[1]) return route.fulfill({status: 409, json: {code: 'review_conflict', message: '状态已更新'}})
    return route.fulfill({json: item})
  })
  await page.goto(adminURL + '/admin')
  await expect(page.getByText('¥25.50', {exact: true})).toBeVisible()
  await goToAdminView(page, '订单管理')
  const active = page.getByRole('row').filter({hasText: order.id})
  await expect(active).toContainText('已交付')
  await expect(active).toContainText('1 笔待处理')
  await active.getByRole('button', {name: '查看核对'}).press('Enter')
  await expect(page.getByRole('heading', {level: 1, name: '付款核对'})).toBeVisible()
  const search = page.getByRole('searchbox', {name: '完整订单号'})
  await expect(search).toHaveValue(order.id)
  await expect(page).toHaveURL(adminURL + '/admin?view=reviews')
  const articles = page.getByRole('article')
  await expect(articles).toHaveCount(1)
  await expect(articles).toContainText('回执少 CNY ¥0.01')
  await expect(page.getByText(/全站待处理/)).toContainText('21')
  await search.fill('example-order')
  await search.press('Enter')
  await expect(page.getByRole('heading', {name: '没有符合条件的核对单'})).toBeVisible()
  await button(page, '重置').click()
  await expect(articles).toHaveCount(20)
  await button(page, '加载更多').click()
  await expect(articles).toHaveCount(21)
  const first = page.getByRole('article', {name: '核对单 ' + rows[0].id})
  const second = page.getByRole('article', {name: '核对单 ' + rows[1].id})
  await expect(second).toContainText('不折算差额')
  for (const width of [1440, 1250, 1160, 1000, 881, 810, 740, 570, 480, 390, 320]) {
    await page.setViewportSize({width, height: 840})
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth &&
      [...document.querySelectorAll('nav[aria-label="主导航"]')].every(el => el.scrollWidth <= el.clientWidth)),
    '宽度 ' + width).toBe(true)
  }
  const dialog = page.getByRole('dialog')
  const reason = dialog.getByRole('textbox', {name: '操作原因'})
  for (const name of ['开始核对', '登记已退回']) {
    await first.getByRole('button', {name}).click()
    const confirm = dialog.getByRole('button', {name: '确认' + name})
    await expect(confirm).toBeDisabled()
    await reason.fill('一')
    await expect(confirm).toBeDisabled()
    if (name === '登记已退回') await expect(dialog).toContainText('不会发起退款')
    await reason.fill('  已核对测试记录  ')
    await confirm.click()
    await expect(dialog).toBeHidden()
  }
  expect(posts).toEqual([
    {revision: 2, action: 'start', reason: '已核对测试记录'},
    {revision: 3, action: 'record_return', reason: '已核对测试记录'},
  ])
  await expect(first.getByRole('button')).toHaveCount(0)
  await button(page, '已退回').click()
  await expect(articles).toHaveCount(1)
  await expect(page.getByText(/全站待处理/)).toContainText('20')
  await button(page, '待核对').click()
  await second.getByRole('button', {name: '开始核对'}).click()
  await reason.fill('并发核对')
  await dialog.getByRole('button', {name: '确认开始核对'}).click()
  await expect(dialog.getByRole('alert')).toContainText('核对状态已变化')
  await expect(dialog.getByRole('button', {name: '确认开始核对'})).toBeDisabled()
  await dialog.getByRole('button', {name: '返回列表'}).click()
  await button(page, '核对中').click()
  await expect(second.getByRole('button', {name: '登记已退回'})).toBeVisible()
})

test('已交付订单单列异常款，全部退回的订单无交付，通知可定位订单', async ({page}) => {
  await mockSite(page, 'user')
  await page.goto('/orders')
  const active = page.getByRole('row').filter({hasText: order.id})
  await expect(active).toContainText('已交付')
  await expect(active).toContainText('1 笔待处理 · 2 笔已退回')
  const closed = page.getByRole('row').filter({hasText: returned.id})
  await expect(closed.getByText('已退回', {exact: true})).toBeVisible()
  await closed.getByRole('button', {name: '详情'}).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('本单未入账、未交付')
  await expect(dialog.getByRole('link', {name: '查看我的订阅'})).toHaveCount(0)
  await page.keyboard.press('Escape')
  await page.getByRole('link', {name: /站内通知/}).click()
  await page.getByRole('article', {name: '异常款项已登记退回'}).getByRole('button', {name: '查看订单'}).click()
  await expect(dialog).toContainText(order.id)
  await expect(dialog).toContainText('不影响原订单权益')
  await expect(dialog.getByRole('link', {name: '查看我的订阅'})).toBeVisible()
})

test('历史模拟订单保留独立标记，不展示为实收或管理员赠送', async ({page}) => {
  await mockSite(page, 'user')
  const history = {...order, legacyPayment: true, reviewPending: 0}
  await page.route('/api/orders', route => route.fulfill({json: [history]}))
  await page.route('/api/orders/' + history.id, route => route.fulfill({json: history}))
  await page.route('/api/orders/' + history.id + '/events', route => route.fulfill({json: {
    items: [{kind: 'payment.returned', createdAt}, {kind: 'payment.applied', createdAt}], nextBefore: '',
  }}))
  await page.goto('/orders')
  await expect(page.getByRole('row').filter({hasText: history.id})).toContainText('历史模拟订单')
  await button(page, '详情').click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('不涉及真实资金')
  await expect(dialog).toContainText('历史模拟退回')
  await expect(dialog).toContainText('历史模拟入账')
  await expect(dialog).not.toContainText(/管理员赠送|付款已入账/)
})

test('客服工作台无付款核对入口或请求', async ({page}) => {
  await mockSite(page, 'support')
  const requests: string[] = []
  page.on('request', req => { if (req.url().includes('/payment-reviews')) requests.push(req.url()) })
  await page.goto(adminURL + '/admin')
  await expect(page.getByRole('heading', {name: '暂无工单'})).toBeVisible()
  await expect(page.getByRole('link', {name: '客服工作台'})).toBeVisible()
  await expect(page.getByRole('link', {name: '付款核对'})).toHaveCount(0)
  expect(requests).toEqual([])
})
