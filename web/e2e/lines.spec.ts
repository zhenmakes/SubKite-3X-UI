// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { adminURL } from './portals'
import { goToAdminView, openAdminMenu } from './admin-nav'
import { expect, test, type Page } from '@playwright/test'
import type { AdminLine, AdminPlan, LineInput, Subscription } from '../src/api/client'

const line: AdminLine = {
  code: 'EDGE_A', name: '演示甲', enabled: true, panelId: '', panelName: '', inboundId: 0,
  revision: 1, planCount: 0, activePlanCount: 0,
}
const plan: AdminPlan = {
  id: 'sample', revision: '2', active: true, name: '月度体验', currency: 'CNY', days: 30,
  quotaBytes: '10737418240', priceMinor: '1900', topupMinor: '500', topupBytes: '1073741824',
  lines: [line.name], lineCodes: [line.code],
}
const panel = {id: 'panel-1', name: '主控 A', enabled: true}

async function mockSite(page: Page, role = 'admin') {
  await page.route(url => url.pathname.startsWith('/api/'), route => {
    const path = new URL(route.request().url()).pathname
    if (route.request().method() !== 'GET') return route.fulfill({status: 400, json: {message: '未预期的写操作'}})
    if (path === '/api/setup') return route.fulfill({json: {initialized: true, database: 'sqlite'}})
    if (path === '/api/site') return route.fulfill({json: {siteName: 'SubKite', logoUrl: '', registrationEnabled: true}})
    if (path === '/api/me') return route.fulfill({json: {id: 'test', email: 'user@example.test', role}})
    if (path === '/api/admin/overview') return route.fulfill({json: {
      database: 'sqlite', users: 0, disabledUsers: 0, orders: 0, paidOrders: 0, revenueMinor: '0',
      activeSubscriptions: 0, attentionOrders: 0, activePlans: 1,
    }})
    if (path === '/api/admin/panels') return route.fulfill({json: [panel]})
    if (path === '/api/admin/plans') return route.fulfill({json: [plan]})
    return route.fulfill({json: []})
  })
}

async function layout(page: Page, widths: number[]) {
  for (const width of widths) {
    await page.setViewportSize({width, height: 830})
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth &&
      [...document.querySelectorAll('[role=dialog], .staff-sidebar nav')].every(el => el.scrollWidth <= el.clientWidth)),
    '页面宽度 ' + width).toBe(true)
  }
}

test('登记线路映射、解绑、启停与确认移除，不请求远端连接测试', async ({page}) => {
  await mockSite(page)
  let record: AdminLine | undefined
  const writes: LineInput[] = []
  let checks = 0
  await page.route('**/api/admin/panels/**', route => { checks++; return route.abort() })
  await page.route('**/api/admin/lines**', route => {
    const request = route.request()
    if (request.method() === 'GET') return route.fulfill({json: record ? [record] : []})
    const body = request.postDataJSON()
    expect(body.revision).toBe(record?.revision ?? 0)
    if (request.url().endsWith('/EDGE_A/remove')) {
      expect(body).toEqual({revision: 4, reason: '清理测试'})
      record = undefined
      return route.fulfill({json: {message: '已移除'}})
    }
    expect(request.url().endsWith(record ? '/lines/EDGE_A' : '/lines')).toBe(true)
    writes.push(body)
    record = {...line, ...body, panelName: body.panelId ? panel.name : '', revision: body.revision + 1}
    return route.fulfill({json: record})
  })
  await page.goto(adminURL + '/admin')
  const button = (name: string) => page.getByRole('button', {name, exact: true})
  const field = (name: string) => page.getByLabel(name, {exact: true})
  await goToAdminView(page, '线路管理', true)
  await expect(page.getByRole('heading', {name: '新建首条线路'})).toBeVisible()
  await button('新建线路').press('Enter')
  await expect(field('线路代码')).toBeFocused()
  await field('线路代码').fill(line.code)
  await field('线路名称').fill(line.name)
  await field('关联主控').selectOption(panel.id)
  await field('入站 ID').fill('0')
  await field('操作原因').fill('登记入站')
  await button('保存线路').click()
  await expect(page.getByRole('alert')).toHaveText('请输入 1 至 2147483647 的整数')
  await field('入站 ID').fill('12')
  await layout(page, [320, 390, 1440])
  await button('保存线路').click()
  await expect(page.getByText('主控 A · #12')).toBeVisible()
  expect(writes[0]).toEqual({code: line.code, name: line.name, enabled: true, panelId: panel.id, inboundId: 12,
    revision: 0, reason: '登记入站'})
  await button('编辑').click()
  await expect(field('线路代码')).toHaveAttribute('readonly')
  await expect(field('关联主控')).toHaveValue(panel.id)
  await expect(field('入站 ID')).toHaveValue('12')
  await field('关联主控').selectOption('')
  await expect(field('入站 ID')).toHaveCount(0)
  await field('操作原因').fill('解绑主控')
  await button('保存修改').click()
  await expect(page.getByText('纯模拟', {exact: true})).toBeVisible()
  expect(writes[1]).toMatchObject({panelId: '', inboundId: 0, revision: 1})
  for (const action of ['停用', '启用']) {
    await button(action).click()
    await field('操作原因').fill(action + '测试')
    await button('确认' + action + '线路').click()
    await expect(page.getByText('已' + action, {exact: true})).toBeVisible()
  }
  expect(writes.map(item => item.enabled)).toEqual([true, true, false, true])
  await button('移除线路').click()
  await page.keyboard.press('Escape')
  await button('移除线路').click()
  await field('操作原因').fill('清理测试')
  await button('确认移除线路').click()
  await expect(page.getByRole('heading', {name: '新建首条线路'})).toBeVisible()
  expect(checks).toBe(0)
})

test('线路列表显示引用，禁止停用在售线路与移除引用，版本冲突可重新载入', async ({page}) => {
  await mockSite(page)
  let record = {...line, planCount: 1, activePlanCount: 1}
  const other = {...line, code: 'ABCDEFGHIJKLMN0123456789', name: 'W'.repeat(48),
    panelName: 'X'.repeat(48), panelId: panel.id, inboundId: 2147483647, planCount: 1}
  await page.route('**/api/admin/lines**', route => {
    if (route.request().method() === 'GET') return route.fulfill({json: [record, other]})
    record = {...record, name: '更新后的线路', revision: 2}
    return route.fulfill({status: 409, json: {code: 'line_conflict', message: '线路已更新'}})
  })
  await page.goto(adminURL + '/admin')
  await goToAdminView(page, '线路管理')
  const row = page.getByRole('row').filter({hasText: line.code})
  await expect(row.getByRole('button', {name: '停用'})).toBeDisabled()
  await expect(row.getByRole('button', {name: '移除线路'})).toBeDisabled()
  await row.getByText('1 个套餐 · 1 在售').press('Enter')
  await expect(row.getByText(/月度体验/)).toBeVisible()
  await layout(page, [1440, 1200, 1140, 1090, 1040, 1000, 881, 850, 741, 650, 550, 390, 320])
  await openAdminMenu(page)
  await page.getByRole('button', {name: '外观主题'}).click()
  await page.getByRole('menuitemradio', {name: '浅色'}).click()
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light')
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toBeHidden()
  await layout(page, [320, 390, 1024, 1440])
  await page.getByRole('searchbox').fill(line.code)
  await row.getByRole('button', {name: '编辑'}).click()
  await expect(page.getByRole('switch')).toHaveCount(0)
  await page.getByLabel('操作原因').fill('测试冲突')
  await page.getByRole('button', {name: '保存修改'}).click()
  await expect(page.getByRole('button', {name: '保存修改'})).toBeDisabled()
  await page.getByRole('button', {name: '重新载入列表'}).click()
  await expect(row.getByText('更新后的线路')).toBeVisible()
})

test('新建套餐按默认顺序选线，键盘调整顺序，替换停用线路后可上架', async ({page}) => {
  await mockSite(page)
  const lines = [
    {...line, code: 'US', name: '乙线'}, {...line, code: 'JP', name: '甲线'}, line,
    {...line, code: 'OLD', name: '过期线路', enabled: false},
  ]
  let draft = {...plan, active: false, lineCodes: ['OLD'], lines: ['过期线路']}
  const writes: string[][] = []
  await page.route('**/api/admin/lines', route => route.fulfill({json: lines}))
  await page.route('**/api/admin/plans**', route => {
    if (route.request().method() === 'GET') return route.fulfill({json: [draft]})
    const body = route.request().postDataJSON()
    writes.push(body.lineCodes)
    if (route.request().url().endsWith('/sample')) {
      draft = {...draft, ...body, lines: body.lineCodes.map((code: string) => lines.find(l => l.code === code)?.name)}
    }
    return route.fulfill({json: draft})
  })
  await page.goto(adminURL + '/admin')
  const button = (name: string) => page.getByRole('button', {name, exact: true})
  await goToAdminView(page, '套餐管理')
  await expect(button('上架')).toBeDisabled()
  await button('新建套餐').click()
  const dialog = page.getByRole('dialog')
  const picker = dialog.getByRole('combobox', {name: '可选线路'})
  const selected = dialog.getByRole('listitem')
  await expect(selected).toHaveText([/甲线/, /乙线/])
  await expect(picker.getByRole('option')).toHaveCount(1)
  await button('添加线路').click()
  await button('上移 演示甲').press('Enter')
  await expect(selected).toHaveText([/甲线/, /演示甲/, /乙线/])
  await button('移除 甲线').press('Enter')
  await expect(picker).toBeFocused()
  await layout(page, [320, 390, 1440])
  for (const [name, value] of [['套餐名称', '测试新套餐'], ['套餐价格', '10'], ['套餐流量', '5'],
    ['加购价格', '1'], ['加购流量', '2'], ['操作原因', '创建测试']]) {
    await dialog.getByRole('textbox', {name}).fill(value)
  }
  await button('创建套餐').click()
  await expect(dialog).toBeHidden()
  expect(writes[0]).toEqual([line.code, 'US'])
  await button('编辑').click()
  await button('移除 过期线路').click()
  await expect(picker.getByRole('option', {name: /过期线路/})).toHaveCount(0)
  await dialog.getByRole('textbox', {name: '操作原因'}).fill('更换线路')
  await button('保存修改').click()
  await expect(dialog.getByRole('alert')).toHaveText('请至少选择一条线路')
  await picker.selectOption(line.code)
  await button('添加线路').click()
  await button('保存修改').click()
  await expect(dialog).toBeHidden()
  await button('上架').click()
  await dialog.getByRole('textbox', {name: '操作原因'}).fill('测试上架')
  await button('确认上架套餐').click()
  await expect(button('下架')).toBeVisible()
  expect(writes.slice(1)).toEqual([[line.code], [line.code]])
})

test('管理员仅能为合格线路明确启用自动交付，编辑与上下架均保留交付方式', async ({page}) => {
  await mockSite(page)
  const lines = [{...line, panelId: panel.id, panelName: panel.name, inboundId: 1, autoDelivery: true},
    {...line, code: 'LOCAL', name: '样例线路'}]
  let saved = plan
  const writes: boolean[] = []
  await page.route('**/api/admin/lines', route => route.fulfill({json: lines}))
  await page.route('**/api/admin/plans**', route => {
    if (route.request().method() !== 'GET') {
      const body = route.request().postDataJSON()
      writes.push(body.autoDelivery)
      saved = {...saved, ...body, revision: String(Number(saved.revision) + 1)}
    }
    return route.fulfill({json: route.request().method() === 'GET' ? [saved] : saved})
  })
  await page.goto(adminURL + '/admin')
  await goToAdminView(page, '套餐管理')
  const button = (name: string) => page.getByRole('button', {name, exact: true})
  const dialog = page.getByRole('dialog')
  const mode = dialog.getByRole('combobox', {name: '交付方式'})
  await button('编辑').click()
  await expect(mode).toHaveValue('local')
  await button('添加线路').click()
  await expect(mode.getByRole('option', {name: '3X-UI 自动交付'})).toBeDisabled()
  await button('移除 样例线路').click()
  await mode.selectOption('automatic')
  await expect(dialog).toContainText('在「主控 A」创建真实客户端')
  await button('添加线路').click()
  await expect(button('保存修改')).toBeDisabled()
  await button('移除 样例线路').click()
  await layout(page, [320, 390, 1440])
  await dialog.getByLabel('操作原因').fill('启用主控交付')
  await button('保存修改').click()
  await expect(dialog).toBeHidden()
  await expect(page.getByRole('row').filter({hasText: plan.name})).toContainText('3X-UI 自动交付')
  for (const action of ['下架', '上架']) {
    await button(action).click()
    await dialog.getByLabel('操作原因').fill('测试' + action)
    await button('确认' + action + '套餐').click()
    await expect(dialog).toBeHidden()
  }
  expect(writes).toEqual([true, true, true])
  await button('编辑').click()
  await expect(mode).toHaveValue('automatic')
})

test('购买展示当前套餐线路，续费和加购展示原订阅线路，长名称不撑开移动端', async ({page}) => {
  await mockSite(page, 'user')
  const original = 'W'.repeat(48)
  const sub: Subscription = {
    id: 'sub-1', planId: plan.id, planName: plan.name, version: 2, hasLink: false, linkRevision: '0',
    status: 'active', totalBytes: plan.quotaBytes, usedBytes: '0', updatedAt: '2026-11-18T00:00:00Z',
    usageAt: '', usageCheckedAt: '', usageReview: false, usageStale: false, usageCounters: [],
    expiresAt: '2035-10-18T00:00:00Z', lines: [{code: 'OLD', name: original, status: 'ready'}],
  }
  const names = Array.from({length: 16}, (_, i) => '当前线路' + (i + 1))
  await page.route('/api/plans', route => route.fulfill({json: [{...plan, lines: names}]}))
  await page.route('/api/subscriptions', route => route.fulfill({json: [sub]}))
  await page.goto('/')
  await page.getByText('共 16 条').press('Enter')
  await expect(page.getByText('当前线路16', {exact: true})).toBeVisible()
  await layout(page, [1024, 390, 320])
  await page.getByRole('button', {name: '立即订阅'}).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByText(names.join('、'))).toBeVisible()
  await page.keyboard.press('Escape')
  await page.getByRole('link', {name: '我的订阅'}).click()
  await expect(page.getByText(original)).toBeVisible()
  await layout(page, [1440, 390, 320])
  for (const name of ['续费', '加购流量']) {
    await page.getByRole('button', {name, exact: true}).click()
    await expect(dialog.getByText(original)).toBeVisible()
    await expect(dialog).not.toContainText('当前线路')
    await layout(page, [320])
    await page.keyboard.press('Escape')
  }
})

test('周期套餐独立定价，编辑锁定计费模式且上下架保留原价', async ({page}) => {
  await mockSite(page)
  await page.addInitScript(() => localStorage.setItem('subkite.theme', 'light'))
  const drafts: AdminPlan[] = []
  await page.route('**/api/admin/lines', route => route.fulfill({json: [line]}))
  await page.route('**/api/admin/plans**', route => {
    const request = route.request()
    if (request.method() === 'GET') return route.fulfill({json: drafts.slice(-1)})
    drafts.push({...plan, ...request.postDataJSON()})
    return route.fulfill({json: drafts.at(-1)})
  })
  await page.goto(adminURL + '/admin')
  const button = (name: string) => page.getByRole('button', {name, exact: true})
  await goToAdminView(page, '套餐管理')
  await button('新建套餐').click()
  const dialog = page.getByRole('dialog')
  const mode = dialog.getByRole('combobox', {name: '计费模式'})
  const field = (name: string) => dialog.getByRole('textbox', {name: new RegExp('^' + name)})
  await mode.selectOption('monthly')
  await expect(field('有效期')).toHaveCount(0)
  for (const [name, value] of [['套餐名称', '按月重置套餐'], ['每月流量', '60'], ['加购价格', '5'],
    ['加购流量', '10'], ['操作原因', '录入多周期价格']]) await field(name).fill(value)
  await button('创建套餐').click()
  await expect(dialog.getByRole('alert')).toHaveText('请至少选择一个计费周期')
  for (const [name, price] of [['年付', '280'], ['季付', '79.05']]) {
    await dialog.getByRole('checkbox', {name, exact: true}).press('Space')
    await field(name + '总价').fill(price)
  }
  await layout(page, [320, 390, 1440])
  await button('创建套餐').click()
  await expect(dialog).toBeHidden()
  const periods = [{months: 3, priceMinor: '7905'}, {months: 12, priceMinor: '28000'}]
  expect(drafts[0]).toMatchObject({periods, priceMinor: '7905', days: 0, quotaBytes: '64424509440'})
  await button('编辑').click()
  await expect(mode).toBeDisabled()
  await expect(mode).toHaveValue('monthly')
  await expect(field('季付总价')).toHaveValue('79.05')
  await field('操作原因').fill('调整年付价格')
  await field('年付总价').fill('278.88')
  await button('保存修改').click()
  await expect(dialog).toBeHidden()
  await button('上架').click()
  await field('操作原因').fill('测试上架')
  await button('确认上架套餐').click()
  await expect(button('下架')).toBeVisible()
  expect(drafts[2].periods).toEqual([periods[0], {months: 12, priceMinor: '27888'}])
})
