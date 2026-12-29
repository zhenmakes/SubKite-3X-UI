// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, test, type Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import type { Subscription } from '../src/api/client'

function button(page: Page, name: string) {
  return page.getByRole('button', {name, exact: true})
}

test('管理员授予和撤销客服，客服只处理工单并查看关联进度，变更后需重新登录', async ({page, request, browser, baseURL}) => {
  const email = process.env.SUBKITE_TEST_ADMIN_EMAIL
  const password = process.env.SUBKITE_TEST_ADMIN_PASSWORD
  test.skip(!email || !password, '隔离测试管理员未配置')
  const headers = {'X-Requested-With': 'XMLHttpRequest'}
  const customer = {email: randomUUID() + '@example.test', password: randomUUID()}
  const agent = {email: randomUUID() + '@example.test', password: randomUUID()}
  expect((await page.request.post('/api/auth/login', {headers, data: {email, password}})).ok()).toBe(true)
  expect((await request.post('/api/auth/register', {headers, data: customer})).ok()).toBe(true)
  const order = await request.post('/api/orders', {headers, data: {kind: 'purchase', planId: 'duo', requestId: randomUUID()}})
  expect(order.ok()).toBe(true)
  const {id, planName} = await order.json()
  const payment = await request.post('/api/orders/' + id + '/pay', {headers})
  expect(payment.ok()).toBe(true)
  const {subscriptionId} = await payment.json()
  await expect.poll(async () => {
    const list: Subscription[] = await (await request.get('/api/subscriptions')).json()
    return list.find(sub => sub.id === subscriptionId)?.status
  }).toBe('active')
  const subject = '客户咨询 ' + randomUUID()
  for (const [resourceType, resourceId] of [['order', id], ['subscription', subscriptionId], ['none', '']]) {
    const ticket = await request.post('/api/tickets', {headers, data: {
      subject: subject + resourceType, body: '请协助核对状态', resourceType, resourceId, requestId: randomUUID(),
    }})
    expect(ticket.ok()).toBe(true)
  }

  const agentBrowser = await browser.newContext({baseURL, viewport: {width: 390, height: 844}})
  try {
    const staff = await agentBrowser.newPage()
    expect((await staff.request.post('/api/auth/register', {headers, data: agent})).ok()).toBe(true)
    expect((await staff.request.get('/api/admin/tickets')).status()).toBe(403)
    const paths: string[] = []
    staff.on('request', req => {
      const path = new URL(req.url()).pathname
      if (path.startsWith('/api/admin/')) paths.push(path)
    })

    await page.goto('/admin')
    await button(page, '用户管理').click()
    await page.getByRole('searchbox').fill(agent.email)
    const row = page.getByRole('row').filter({hasText: agent.email})
    const reason = '工单权限验收-' + randomUUID()
    const change = async (name: string) => {
      await row.getByRole('button', {name, exact: true}).click()
      const dialog = page.getByRole('dialog', {name})
      const confirm = dialog.getByRole('button', {name: '确认' + name})
      await expect(dialog).toContainText('所有设备上退出登录')
      await dialog.getByRole('textbox').fill('短')
      await expect(confirm).toBeDisabled()
      await dialog.getByRole('textbox').fill(reason)
      await confirm.click()
      await expect(dialog).toBeHidden()
      expect((await staff.request.get('/api/me')).status()).toBe(401)
    }
    await change('授予客服')
    await expect(row).toContainText('· 客服')
    expect((await staff.request.post('/api/auth/login', {headers, data: agent})).ok()).toBe(true)
    expect((await staff.request.get('/api/admin/users')).status()).toBe(403)
    await staff.goto('/admin')
    const workspace = staff.getByRole('link', {name: '客服工作台'})
    await expect(staff.getByRole('heading', {name: '客服工作台'})).toBeVisible()
    await expect(staff.getByRole('group', {name: '管理视图'})).toHaveCount(0)
    await expect(staff.getByRole('link', {name: '运营管理'})).toHaveCount(0)
    await staff.getByRole('link', {name: '我的工单'}).click()
    await expect(staff.getByRole('heading', {name: '暂无工单'})).toBeVisible()
    await workspace.press('Enter')
    const open = (kind: string) => staff.getByRole('button', {name: subject + kind}).click()
    await open('none')
    await expect(staff.getByText('请协助核对状态')).toBeVisible()
    await expect(staff.getByRole('complementary')).toHaveCount(0)
    expect(paths.some(path => path.endsWith('/context'))).toBe(false)
    await button(staff, '返回工单列表').click()
    await open('order')
    const orderInfo = staff.getByRole('complementary', {name: '关联订单进度'})
    await expect(orderInfo.getByText(planName, {exact: true})).toBeVisible()
    await expect(orderInfo.getByText('已交付', {exact: true})).toBeVisible()
    await expect(staff.getByText(customer.email)).toHaveCount(0)
    await button(staff, '返回工单列表').click()
    await open('subscription')
    const info = staff.getByRole('complementary', {name: '关联订阅进度'})
    await expect(info.getByText('使用中', {exact: true})).toBeVisible()
    await expect(info.getByText(/到期时间/)).toBeVisible()
    await expect(info.locator('.ready').first()).toBeVisible()
    await expect(info.getByRole('link')).toHaveCount(0)
    expect(await staff.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    await staff.getByRole('textbox', {name: '回复内容'}).fill('已确认订阅生效。')
    await button(staff, '发送回复').click()
    await expect(staff.getByText('已确认订阅生效。')).toBeVisible()
    expect(new Set(paths.filter(path => path.endsWith('/context'))).size).toBe(2)
    expect(paths.every(path => path.startsWith('/api/admin/tickets'))).toBe(true)
    await change('撤销客服')
    await expect(row).toContainText('· 普通用户')
    await button(staff, '刷新').click()
    await expect(staff.getByRole('heading', {name: '登录后查看账户信息'})).toBeVisible()
    await expect(staff.getByText('已确认订阅生效。')).toHaveCount(0)
    expect((await staff.request.post('/api/auth/login', {headers, data: agent})).ok()).toBe(true)
    expect((await staff.request.get('/api/admin/tickets')).status()).toBe(403)
    await staff.reload()
    await expect(staff.getByText('此页面仅限管理员使用。')).toBeVisible()
    await expect(workspace).toHaveCount(0)
    await button(page, '审计日志').click()
    await page.getByRole('searchbox').fill(reason)
    const records = page.getByRole('row').filter({hasText: reason})
    await expect(records).toHaveCount(2)
    await expect(records.getByText('授予客服权限')).toBeVisible()
    await expect(records.getByText('撤销客服权限')).toBeVisible()
  } finally {
    await agentBrowser.close()
  }
})

test('客服权限冲突刷新角色并阻止旧确认，禁用后启用不会恢复客服身份', async ({page}) => {
  const createdAt = '2026-12-01T10:00:00Z'
  const target = {
    id: 'target', role: 'user', supportRevision: 4, email: 'target@example.test',
    createdAt, disabledAt: '', orders: 0, subscriptions: 0,
  }
  const admin = {...target, id: 'admin', role: 'admin', email: 'admin@example.test'}
  let changes = 0
  await page.route('/api/**', route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    const json = (data: unknown, status = 200) => route.fulfill({json: data, status})
    if (path === '/api/setup') return json({initialized: true, database: 'sqlite'})
    if (path === '/api/site') return json({siteName: 'SubKite', registrationEnabled: true})
    if (path === '/api/me') return json(admin)
    if (path === '/api/notifications/unread') return json({unreadCount: 0})
    if (path === '/api/admin/overview') return json({
      users: 1, activeSubscriptions: 0, activePlans: 0, orders: 0, paidOrders: 0, attentionOrders: 0,
      revenueMinor: '0', database: 'sqlite', disabledUsers: 0,
    })
    if (path === '/api/admin/users') return json([admin, target])
    if (path === '/api/admin/users/target/support') {
      expect(request.postDataJSON()).toEqual({enabled: true, revision: 4, reason: '新客服培训'})
      changes++
      target.role = 'support'
      target.supportRevision++
      return json({code: 'support_conflict', message: '权限已更新'}, 409)
    }
    if (path === '/api/admin/users/target/disable') {
      target.role = 'user'
      target.disabledAt = createdAt
      target.supportRevision++
      return json({message: '已禁用'})
    }
    if (path === '/api/admin/users/target/enable') {
      target.disabledAt = ''
      return json({message: '已启用'})
    }
    return json([])
  })
  await page.goto('/admin')
  await button(page, '用户管理').click()
  const row = page.getByRole('row').filter({hasText: target.email})
  await expect(page.getByRole('row').filter({hasText: admin.email}).getByRole('button')).toHaveCount(0)
  await page.setViewportSize({width: 320, height: 840})
  await row.getByRole('button', {name: '授予客服'}).press('Enter')
  const dialog = page.getByRole('dialog')
  const confirm = dialog.getByRole('button', {name: '确认授予客服'})
  const input = dialog.getByRole('textbox')
  await input.fill('长'.repeat(301))
  await expect(confirm).toBeDisabled()
  await input.fill('  新客服培训  ')
  await confirm.press('Enter')
  await expect(dialog.getByRole('alert')).toContainText('核对最新角色')
  await expect(confirm).toBeDisabled()
  await dialog.getByRole('button', {name: '返回用户列表'}).click()
  expect(changes).toBe(1)
  await expect(row.getByRole('button', {name: '撤销客服'})).toBeVisible()
  for (const name of ['禁用', '启用']) {
    await row.getByRole('button', {name}).click()
    await expect(dialog).toContainText('不会自动恢复')
    await input.fill('停用测试')
    await dialog.getByRole('button', {name: '确认' + name + '用户'}).click()
    await expect(dialog).toBeHidden()
    await expect(row.getByRole('button', {name: '撤销客服'})).toHaveCount(0)
    await expect(row.getByRole('button', {name: '授予客服'})).toHaveCount(name === '禁用' ? 0 : 1)
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
})

test('客服工作台隔离后台数据，进度失败支持重试，不展示与工单不符的记录', async ({page}) => {
  const createdAt = '2026-12-01T10:00:00Z'
  const ticket = {
    id: 'topic', subject: '咨询到期日', status: 'waiting_staff', revision: 1,
    resourceType: 'subscription', resourceId: 'mine', createdAt, updatedAt: createdAt,
  }
  const detail = {ticket, messages: [{revision: 1, staff: false, body: '何时开始计时？', kind: 'created', createdAt}]}
  const denied: string[] = []
  let reads = 0
  let scenario: 'offline' | 'mismatch' | 'ready' = 'offline'
  await page.route('/api/**', route => {
    const path = new URL(route.request().url()).pathname
    const json = (data: unknown, status = 200) => route.fulfill({json: data, status})
    if (path === '/api/setup') return json({initialized: true, database: 'sqlite'})
    if (path === '/api/site') return json({siteName: 'SubKite', registrationEnabled: true})
    if (path === '/api/me') return json({id: 'staff', email: 'staff@example.test', role: 'support'})
    if (path === '/api/notifications/unread') return json({unreadCount: 0})
    if (path === '/api/admin/tickets') return json({items: [ticket], nextBefore: '', waitingCount: 1})
    if (path === '/api/admin/tickets/topic' || path === '/api/tickets/topic') return json(detail)
    if (path === '/api/admin/tickets/topic/context') {
      reads++
      if (scenario === 'offline') return json({code: 'unavailable', message: '暂时无法加载进度'}, 503)
      if (scenario === 'mismatch') return json({
        resourceType: 'subscription', resourceId: 'other', planName: '不属于当前工单', lines: [],
      })
      return json({
        resourceType: 'subscription', resourceId: 'mine', status: 'provisioning', planName: '按需开通',
        updatedAt: createdAt, expiresAt: '', lines: [{name: 'W'.repeat(48), code: 'TEST', status: 'failed'}],
      })
    }
    if (path.startsWith('/api/admin/')) denied.push(path)
    return json([])
  })
  await page.goto('/admin')
  await page.getByRole('button', {name: ticket.subject}).press('Enter')
  await expect(page.getByRole('alert')).toContainText('暂时无法加载进度')
  scenario = 'mismatch'
  await button(page, '重试').click()
  await expect(page.getByRole('alert')).toContainText('当前记录与工单不符')
  await expect(page.getByText('不属于当前工单')).toHaveCount(0)
  scenario = 'ready'
  await button(page, '刷新').click()
  await expect(page.getByText(/尚未开始计时/)).toBeVisible()
  await expect(page.getByText('失败', {exact: true})).toBeVisible()
  for (const width of [1280, 881, 810, 741, 740, 390, 320]) {
    await page.setViewportSize({width, height: 840})
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), '宽度 ' + width).toBe(true)
  }
  const initial = reads
  await page.goto('/tickets#ticket-topic')
  await expect(page.getByRole('heading', {name: ticket.subject})).toBeVisible()
  await expect(page.getByRole('complementary')).toHaveCount(0)
  expect(reads).toBe(initial)
  expect(denied).toEqual([])
})
