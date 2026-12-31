// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { randomUUID } from 'node:crypto'
import { expect, test, type Locator, type Page } from '@playwright/test'
import type { Order, Panel, Plan, Subscription } from '../src/api/client'
import { goToAdminView } from './admin-nav'
import { adminURL, userURL } from './portals'

const createdAt = '2026-12-01T01:02:03Z'
const plan: Plan = {
  id: 'example', revision: '1', name: '测试套餐', priceMinor: '2500', currency: 'CNY',
  days: 30, quotaBytes: '3221225472', topupBytes: '1073741824', topupMinor: '300', lines: ['线路甲', '线路乙'],
}
const panel: Panel = {
  id: randomUUID(), name: '隔离主控', origin: 'https://example.test', hasBasePath: false, enabled: true,
  checkStatus: 'unchecked', revision: 2, checkedAt: '', latencyMs: 0,
}
const order: Order = {
  id: randomUUID(), kind: 'purchase', status: 'pending', planName: plan.name, currency: 'CNY', amountMinor: '2500',
  createdAt, payBefore: '2035-01-01T12:00:00Z', subscriptionId: '', reviewPending: 0, reviewReturned: 0,
  lines: plan.lines.map((name, i) => ({name, code: 'TEST' + i, status: 'ready'})),
}
const sub: Subscription = {
  id: randomUUID(), planName: plan.name, planId: plan.id, status: 'active', version: 2, hasLink: false, linkRevision: '0',
  expiresAt: '2035-02-01T12:00:00Z', updatedAt: createdAt, totalBytes: plan.quotaBytes, usedBytes: '1073741824',
  usageAt: createdAt, usageCheckedAt: createdAt, usageReview: false, usageStale: false, usageCounters: [],
  lines: order.lines, xuiDelivery: true,
}
const button = (root: Page | Locator, name: string) => root.getByRole('button', {name, exact: true})

async function mockSite(page: Page) {
  // Clipboard writes, including one-time links, must stay in this page.
  await page.addInitScript(() => {
    let text = ''
    Object.defineProperty(navigator, 'clipboard', {value: {
      writeText: async (value: string) => { text = value },
      readText: async () => text,
    }})
  })
  await page.route(url => url.pathname.startsWith('/api/'), route => {
    const request = route.request()
    const {origin, pathname: path} = new URL(request.url())
    const json = (data: unknown) => route.fulfill({json: data})
    const role = origin === adminURL ? 'admin' : 'user'
    if (path === '/api/site') return json({siteName: 'SubKite', registrationEnabled: true})
    if (path === '/api/me') return json({id: role, role, email: role + '@example.test'})
    expect(origin).toBe(path === '/api/setup' || path.startsWith('/api/admin/') ? adminURL : userURL)
    if (path === '/api/setup') return json({initialized: true, database: 'sqlite'})
    if (path === '/api/notifications/unread') return json({unreadCount: 0})
    if (path === '/api/plans') return json([plan])
    if (path === '/api/admin/panels') return json([panel])
    if (path === '/api/admin/audit') return json([])
    if (path === '/api/admin/overview') return json({
      database: 'sqlite', users: 1, disabledUsers: 0, activeSubscriptions: 1, activePlans: 1,
      orders: 1, paidOrders: 0, attentionOrders: 0, revenueMinor: '0',
    })
    if (path.endsWith('/events')) return json({items: [], nextBefore: ''})
    expect(request.method(), '禁止未声明的写入').toBe('GET')
    return json([])
  })
}

async function checkWidth(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  const dialog = page.getByRole('dialog')
  if (await dialog.isVisible()) expect(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
}

test('订单列表从空状态自动刷新，确认期间资格撤销时禁止提交', async ({page}) => {
  await mockSite(page)
  await page.clock.install()
  const entries: Order[] = []
  await page.route(adminURL + '/api/admin/orders', route => route.fulfill({json: entries}))
  await page.goto(adminURL + '/admin?view=orders')
  await expect(page.getByRole('heading', {name: '暂无订单'})).toBeVisible()
  entries.push({...order, ownerId: 'user-1', xuiTestPanel: panel.name})
  await page.clock.fastForward(31_000)
  await button(page, '赠送权益').click()
  await page.getByRole('combobox', {name: '交付方式'}).selectOption('xui')
  await page.getByRole('checkbox').check()
  await page.getByLabel('操作原因').fill('模拟订单更新')
  entries[0] = {...order, status: 'cancelled'}
  await page.clock.fastForward(11_000)
  await expect(page.getByRole('dialog')).toContainText('订单状态或测试主控已变更')
  await expect(button(page, '确认赠送')).toHaveCount(0)
})

test('赠送默认本地交付，写入测试主控必须主动选择、确认并提交原因，冲突后不重试', async ({page}) => {
  await mockSite(page)
  const candidate = {...order, ownerId: 'user-1', xuiTestPanel: panel.name}
  const entries: Order[] = [
    candidate, {...order, id: 'ordinary', ownerId: 'user-2'}, {...candidate, id: 'closed', status: 'cancelled'},
    {...candidate, id: 'blank', xuiTestPanel: ' '}, {...order, id: 'unavailable', ownerId: 'user-3', xuiDelivery: true, kind: 'topup'},
  ]
  const posts: unknown[] = []
  await page.route(adminURL + '/api/admin/orders', route => route.fulfill({json: entries}))
  await page.route(adminURL + '/api/admin/orders/*/grant', route => {
    const request = route.request()
    expect(request.method()).toBe('POST')
    expect(request.url()).toBe(adminURL + '/api/admin/orders/' + candidate.id + '/grant')
    posts.push(request.postDataJSON())
    if (posts.length === 1) return route.fulfill({status: 409, json: {code: 'conflict', message: '请核对订单信息'}})
    entries[0] = {...order, status: 'delivered', xuiDelivery: true, gifted: true}
    return route.fulfill({json: entries[0]})
  })
  await page.goto(adminURL + '/admin')
  await goToAdminView(page, '面板管理', true)
  await button(page, '复制面板 ID').press('Enter')
  await expect(button(page, '已复制面板 ID')).toBeVisible()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(panel.id)
  await goToAdminView(page, '订单管理')
  const start = button(page.getByRole('row').filter({hasText: candidate.id}), '赠送权益')
  await expect(button(page, '赠送权益')).toHaveCount(3)
  for (const id of ['ordinary', 'blank']) {
    await button(page.getByRole('row').filter({hasText: id}), '赠送权益').click()
    const local = page.getByRole('dialog')
    await expect(local.getByRole('combobox')).toHaveCount(0)
    await expect(local).toContainText('不会写入 3X-UI 主控')
    await button(local, '取消').click()
  }
  await start.press('Enter')
  const dialog = page.getByRole('dialog')
  const method = dialog.getByRole('combobox', {name: '交付方式'})
  await expect(method).toHaveValue('local')
  await expect(dialog).toContainText('不计入实收')
  await expect(dialog).not.toContainText(panel.name)
  await dialog.getByRole('checkbox').check()
  await method.selectOption('xui')
  await expect(dialog.getByRole('checkbox')).not.toBeChecked()
  for (const text of [order.id, candidate.ownerId, '仅限测试环境', panel.name, '真实测试主控', plan.name, '¥25.00', ...plan.lines]) {
    await expect(dialog).toContainText(text)
  }
  await checkWidth(page)
  await button(dialog, '取消').click()
  expect(posts).toHaveLength(0)
  await page.setViewportSize({width: 320, height: 720})
  await start.click()
  const submit = button(dialog, '确认赠送')
  const reason = dialog.getByLabel('操作原因')
  await method.selectOption('xui')
  await reason.fill('核对通过')
  await expect(submit).toBeDisabled()
  await dialog.getByRole('checkbox').press('Space')
  for (const invalid of [' 字 ', '字'.repeat(301)]) {
    await reason.fill(invalid)
    await expect(submit).toBeDisabled()
  }
  await reason.fill('  核对通过  ')
  await checkWidth(page)
  await submit.click()
  await expect(dialog).toContainText('请核对订单信息')
  await expect(submit).toHaveCount(0)
  await button(dialog, '返回订单列表').click()
  await start.click()
  await expect(method).toHaveValue('local')
  await method.selectOption('xui')
  await expect(dialog.getByRole('checkbox')).not.toBeChecked()
  await reason.fill('重新核对')
  await dialog.getByRole('checkbox').check()
  await submit.evaluate(element => {
    const form = (element as HTMLButtonElement).form!
    form.requestSubmit()
    form.requestSubmit()
  })
  await expect(dialog).toContainText('已赠送权益')
  await button(dialog, '完成').click()
  await expect(start).toHaveCount(0)
  await expect(page.getByRole('row').filter({hasText: order.id})).toContainText('真实测试交付')
  expect(posts).toEqual([{reason: '核对通过', xuiDelivery: true}, {reason: '重新核对', xuiDelivery: true}])
})

test('自动交付订单赠送锁定主控，需填写原因并确认写入', async ({page}) => {
  await mockSite(page)
  const candidate = {...order, ownerId: 'customer', xuiDelivery: true, autoDelivery: true}
  const requests: unknown[] = []
  await page.route(adminURL + '/api/admin/orders', route => route.fulfill({json: [candidate]}))
  await page.route(adminURL + '/api/admin/orders/*/grant', route => {
    requests.push(route.request().postDataJSON())
    return route.fulfill({json: {...candidate, gifted: true, status: 'processing'}})
  })
  await page.goto(adminURL + '/admin?view=orders')
  await expect(page.getByRole('row').filter({hasText: candidate.id})).toContainText('3X-UI 自动交付')
  await button(page, '赠送权益').click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('combobox')).toHaveCount(0)
  await expect(dialog).toContainText('写入真实客户端配置')
  await dialog.getByLabel('操作原因').fill('活动赠送')
  await expect(button(dialog, '确认赠送')).toBeDisabled()
  await dialog.getByRole('checkbox', {name: /允许写入自动交付主控/}).check()
  await button(dialog, '确认赠送').click()
  await expect(dialog).toContainText('已赠送权益')
  expect(requests).toEqual([{reason: '活动赠送', xuiDelivery: true}])
})

test('原测试订阅的赠送续费必须沿用主控，不允许切换为本地交付', async ({page}) => {
  await mockSite(page)
  const renewal = {...order, ownerId: 'user-1', kind: 'renew', subscriptionId: sub.id, xuiDelivery: true, xuiTestPanel: panel.name}
  await page.route(adminURL + '/api/admin/orders', route => route.fulfill({json: [renewal]}))
  await page.route(adminURL + '/api/admin/orders/' + order.id + '/grant', route => {
    expect(route.request().postDataJSON()).toEqual({reason: '赠送续费', xuiDelivery: true})
    return route.fulfill({json: {...renewal, status: 'processing', gifted: true}})
  })
  await page.goto(adminURL + '/admin?view=orders')
  await button(page, '赠送权益').click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('combobox')).toHaveCount(0)
  await expect(dialog).toContainText(panel.name)
  await expect(dialog).toContainText('真实测试主控')
  await dialog.getByLabel('操作原因').fill('赠送续费')
  await dialog.getByRole('checkbox').check()
  await button(dialog, '确认赠送').click()
  await expect(dialog).toContainText('已赠送权益')
})

test('测试订阅只读主控汇总量，暂停与恢复影响真实客户端，状态同步前有提示', async ({page}) => {
  await mockSite(page)
  const record = {...sub}
  await page.route(adminURL + '/api/admin/subscriptions', route => route.fulfill({json: [record]}))
  await page.route(adminURL + '/api/admin/subscriptions/' + sub.id + '/*', route => {
    const action = route.request().url().split('/').pop()
    expect(action).toBe(record.status === 'paused' ? 'resume' : 'pause')
    record.status = action === 'pause' ? 'paused' : 'active'
    record.xuiSyncPending = action === 'pause'
    return route.fulfill({json: record})
  })
  await page.goto(adminURL + '/admin?view=subscriptions')
  const row = page.getByRole('row').filter({hasText: sub.id})
  await expect(row).toContainText('主控汇总用量')
  await expect(button(row, '录入用量')).toHaveCount(0)
  const dialog = page.getByRole('dialog')
  for (const label of ['暂停', '恢复']) {
    await button(row, label).click()
    await expect(dialog).toContainText('影响真实客户端')
    await dialog.getByLabel('操作原因').fill('测试客户端状态同步')
    await button(dialog, '确认' + label + '订阅').click()
    await expect(button(dialog, '完成')).toBeVisible()
    if (label === '暂停') await expect(dialog).toContainText('等待主控同步')
    await button(dialog, '完成').click()
    if (label === '暂停') await expect(row).toContainText('等待主控同步')
    else await expect(row).not.toContainText('等待主控同步')
  }
  record.status = 'paused'
  record.usageReview = true
  await page.reload()
  await expect(button(row, '恢复')).toBeDisabled()
  record.usageReview = false
  await page.reload()
  await expect(button(row, '恢复')).toBeEnabled()
})

test('测试订阅下载使用同一签发地址，分格式复制，两种链接仅在弹窗中显示', async ({page}) => {
  await mockSite(page)
  await page.addInitScript(() => localStorage.setItem('subkite.theme', 'light'))
  const path = '/sub/' + randomUUID()
  let issued = 0, pending = true
  await page.route(userURL + '/api/subscriptions', route =>
    route.fulfill({json: [{...sub, hasLink: true, linkRevision: String(issued + 1), xuiSyncPending: pending}]}))
  await page.route(userURL + '/api/subscriptions/' + sub.id + '/link', route => {
    issued++
    return route.fulfill({json: {url: path}})
  })
  await page.goto('/subscriptions')
  await expect(page.getByText('共享额度 · 主控汇总用量')).toBeVisible()
  await expect(page.getByText('2 GiB', {exact: true})).toBeVisible()
  await expect(page.getByText(/等待主控同步/)).toBeVisible()
  await expect(button(page, '重置订阅链接')).toHaveCount(0)
  await expect(button(page, '续费')).toHaveCount(0)
  await expect(button(page, '撤销订阅链接')).toBeVisible()
  pending = false
  await button(page, '刷新').click()
  await expect(button(page, '重置订阅链接')).toBeVisible()
  await expect(page.getByText(/模拟用量|流量直连|未采集/)).toHaveCount(0)
  for (const width of [1440, 760, 320]) {
    await page.setViewportSize({width, height: 720})
    await checkWidth(page)
  }
  await button(page, '重置订阅链接').click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('真实客户端配置')
  await dialog.locator('input[type=password]').fill(randomUUID())
  await button(dialog, '重置订阅链接').click()
  await expect(dialog).toContainText('通用（Base64）')
  await checkWidth(page)
  for (const [name, suffix] of [['复制 Mihomo 链接', ''], ['复制通用链接', '?format=base64']]) {
    await button(dialog, name).press('Enter')
    expect(await page.evaluate(async expected => (await navigator.clipboard.readText()) === location.origin + expected,
      path + suffix)).toBe(true)
  }
  expect(issued).toBe(1)
  await button(dialog, '关闭').click()
  await expect(dialog).toBeHidden()
  expect(await page.evaluate(part => [document.documentElement.innerHTML, JSON.stringify(localStorage),
    JSON.stringify(sessionStorage), location.href].every(text => !text.includes(part)), path)).toBe(true)
})

test('自动交付新购与原订阅续费仅显示正式渠道，订单进度按交付快照展示', async ({page}) => {
  await mockSite(page)
  await page.route(userURL + '/api/site', route => route.fulfill({json: {
    siteName: 'SubKite', registrationEnabled: true, alipaySandbox: true, stripeLive: true,
  }}))
  const automatic = {xuiDelivery: true, autoDelivery: true}
  let current = {...order, ...automatic}
  let planAutomatic = true
  await page.route(userURL + '/api/plans', route => route.fulfill({json: [{...plan, autoDelivery: planAutomatic}]}))
  await page.route(userURL + '/api/subscriptions', route => route.fulfill({json: [{...sub, ...automatic}]}))
  await page.route(userURL + '/api/orders', route => {
    if (route.request().method() === 'GET') return route.fulfill({json: [current]})
    const {kind, subscriptionId} = route.request().postDataJSON()
    current = {...order, id: randomUUID(), kind, subscriptionId: subscriptionId ?? '', ...automatic}
    return route.fulfill({json: current})
  })
  await page.route(userURL + '/api/orders/*', route => route.fulfill({json: current}))
  await page.route(userURL + '/api/orders/*/events', route => route.fulfill({json: {items: [
    ...(current.status === 'delivered' ? [{kind: 'delivery.delivered', createdAt}] : []),
    {kind: 'order.xui_auto', createdAt},
  ], nextBefore: ''}}))
  await page.goto('/')
  await expect(page.getByText('3X-UI 自动交付', {exact: true})).toBeVisible()
  await expect(page.getByText(/支付宝沙箱/)).toHaveCount(0)
  const dialog = page.getByRole('dialog')
  for (const action of ['立即订阅', '续费', '加购流量']) {
    if (action !== '立即订阅') {
      planAutomatic = false
      await page.goto('/subscriptions')
      await expect(page.getByText('3X-UI 自动交付', {exact: true})).toBeVisible()
    }
    await button(page, action).click()
    await expect(dialog).toContainText('3X-UI 自动交付')
    await button(dialog, '提交订单').click()
    await expect(dialog).toContainText('已绑定 3X-UI 自动交付')
    await expect(dialog.getByRole('button', {name: /支付宝|扫码支付/})).toHaveCount(0)
    await button(dialog, 'Stripe 正式支付').click()
    await expect(dialog).toContainText('自动开通或更新 3X-UI 订阅')
    await expect(dialog).not.toContainText('直连样例')
    await checkWidth(page)
    await button(dialog, '返回订单').click()
    await button(dialog, '关闭').click()
  }
  current.status = 'delivered'
  await page.goto('/orders')
  await button(page.getByRole('row').filter({hasText: current.id}), '详情').click()
  await expect(dialog.getByRole('list')).toContainText('3X-UI 自动交付已完成')
  await expect(dialog).not.toContainText('测试交付')
})

test('周期套餐购买按整期金额筛选渠道，续费保留原月额度，加购不传周期', async ({page}) => {
  await mockSite(page)
  await page.route(userURL + '/api/site', route => route.fulfill({json: {
    siteName: 'SubKite', registrationEnabled: true, epusdtLive: true, epusdtOrigin: 'https://example.test',
  }}))
  const monthly: Plan = {...plan, autoDelivery: true, days: 0, priceMinor: '1', periods: [
    {months: 1, priceMinor: '1'}, {months: 3, priceMinor: '3380'},
    {months: 6, priceMinor: '5602'}, {months: 12, priceMinor: '10899'},
  ]}
  const original = {...sub, autoDelivery: true, monthlyQuotaBytes: '2147483648', nextResetAt: '2035-01-01T12:00:00Z'}
  await page.route(userURL + '/api/plans', route => route.fulfill({json: [monthly, {...plan, id: 'fixed', name: '整期流量'}]}))
  await page.route(userURL + '/api/subscriptions', route => route.fulfill({json: [original]}))
  let current: Order
  const requests: {kind: string; months?: number}[] = []
  await page.route(userURL + '/api/orders', route => {
    const request = route.request()
    if (request.method() === 'GET') return route.fulfill({json: [current]})
    const body = request.postDataJSON()
    requests.push(body)
    const amountMinor = monthly.periods?.find(p => p.months === body.months)?.priceMinor ?? monthly.topupMinor
    current = {...order, ...body, id: randomUUID(), xuiDelivery: true, autoDelivery: true, amountMinor,
      monthlyQuotaBytes: body.kind === 'purchase' ? monthly.quotaBytes : body.kind === 'renew' ? original.monthlyQuotaBytes : undefined}
    return route.fulfill({json: current})
  })
  await page.route(userURL + '/api/orders/*', route => route.fulfill({json: current}))
  await page.setViewportSize({width: 320, height: 840})
  await page.goto('/')
  const dialog = page.getByRole('dialog')
  await button(page, '比较套餐').click()
  await expect(dialog).toContainText('¥108.99')
  await expect(dialog).toContainText('3 GiB/月')
  await checkWidth(page)
  await button(dialog, '保留当前').click()
  await expect(page.locator('.price-caption')).toContainText('暂未开放在线支付')
  await page.getByRole('radio', {name: '月付'}).press('ArrowRight')
  await expect(page.locator('.price-caption')).toContainText('EPUSDT 正式支付')
  await expect(page.locator('.price')).toContainText('¥33.80')
  await checkWidth(page)
  await button(page, '立即订阅').click()
  await expect(dialog.getByRole('radio', {name: '季付'})).toBeChecked()
  await expect(dialog).toContainText('¥33.80')
  await button(dialog, '提交订单').click()
  await expect(dialog).toContainText('季付 · 3 个月')
  await expect(dialog).toContainText('3 GiB')
  await button(dialog, '关闭').click()
  await page.goto('/subscriptions')
  await expect(page.getByText(/下次重置/)).toBeVisible()
  await button(page, '续费').click()
  await dialog.getByText('年付', {exact: true}).click()
  await expect(dialog).toContainText('延长 12 个月')
  await expect(dialog).toContainText('2 GiB')
  await expect(dialog).toContainText('不提前重置')
  await expect(dialog).toContainText('¥108.99')
  await checkWidth(page)
  await button(dialog, '提交订单').click()
  await expect(dialog).toContainText('年付 · 12 个月')
  await button(dialog, '关闭').click()
  await button(page, '加购流量').click()
  await expect(dialog.getByRole('radio')).toHaveCount(0)
  await expect(dialog).toContainText('加购流量仅当期有效')
  await expect(dialog).toContainText('¥3.00')
  await button(dialog, '提交订单').click()
  await expect(dialog).toContainText('加购有效期')
  expect(requests).toMatchObject([{kind: 'purchase', months: 3}, {kind: 'renew', months: 12}, {kind: 'topup'}])
  expect(requests[2]).not.toHaveProperty('months')
})

test('测试订阅的续费和加购暂无在线支付，用户可以取消，已交付记录与模拟交付区分', async ({page}) => {
  await mockSite(page)
  const delivered: Order = {...order, xuiDelivery: true, gifted: true, status: 'delivered'}
  let current: Order
  await page.route(userURL + '/api/subscriptions', route => route.fulfill({json: [sub]}))
  await page.route(userURL + '/api/orders', route => {
    if (route.request().method() === 'GET') return route.fulfill({json: [delivered, current]})
    const {kind, subscriptionId} = route.request().postDataJSON()
    expect(subscriptionId).toBe(sub.id)
    current = {...order, id: randomUUID(), kind, subscriptionId, xuiDelivery: true}
    return route.fulfill({json: current})
  })
  await page.route(userURL + '/api/orders/*', route => route.fulfill({json:
    route.request().url().endsWith(delivered.id) ? delivered : current}))
  await page.route(userURL + '/api/orders/*/cancel', route => {
    current.status = 'cancelled'
    return route.fulfill({json: current})
  })
  await page.route(userURL + '/api/orders/' + delivered.id + '/events', route =>
    route.fulfill({json: {items: [{kind: 'delivery.delivered', createdAt}], nextBefore: ''}}))
  await page.goto('/subscriptions')
  const dialog = page.getByRole('dialog')
  for (const action of ['续费', '加购流量']) {
    await button(page, action).click()
    await expect(dialog).toContainText('暂未开放在线支付')
    await button(dialog, '提交订单').click()
    await expect(dialog).toContainText('待处理')
    await expect(dialog).toContainText('仅支持在原测试主控交付')
    await expect(dialog.getByRole('button', {name: /支付/})).toHaveCount(0)
    if (action === '续费') {
      await button(dialog, '取消订单').click()
      await expect(dialog).toContainText('已取消')
    }
    await button(dialog, '关闭').click()
  }
  await page.goto('/orders')
  await expect(page.getByText('待处理', {exact: true})).toBeVisible()
  await expect(button(page, '去支付')).toHaveCount(0)
  await button(page.getByRole('row').filter({hasText: delivered.id}), '详情').click()
  await expect(dialog.getByRole('list')).toContainText('测试交付已完成')
  await expect(dialog).not.toContainText('模拟交付')
})
