// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { adminURL } from './portals'
import { goToAdminView } from './admin-nav'
import { expect, test, type Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import type { Panel, PanelInput } from '../src/api/client'

test.use({baseURL: adminURL})

const panels = '/api/admin/panels'
const initial: Panel = {id: randomUUID(), name: '主控 A', origin: 'https://panel.example.test',
  enabled: true, hasBasePath: true, revision: 1, checkedAt: '', latencyMs: 0, checkStatus: 'unchecked'}

async function admin(page: Page) {
  const user = {id: randomUUID(), email: 'admin@example.test', role: 'admin'}
  await page.route('/api/**', route => {
    const path = new URL(route.request().url()).pathname
    if (path.startsWith(panels)) return route.fallback()
    if (path === '/api/setup') return route.fulfill({json: {initialized: true, database: 'sqlite'}})
    if (path === '/api/site') return route.fulfill({json: {siteName: 'SubKite', logoUrl: '', registrationEnabled: true}})
    if (path === '/api/me') return route.fulfill({json: user})
    if (path === '/api/admin/overview') return route.fulfill({json: {
      database: 'sqlite', users: 0, disabledUsers: 0, orders: 0, paidOrders: 0, revenueMinor: '0',
      activeSubscriptions: 0, attentionOrders: 0, activePlans: 0,
    }})
    return route.fulfill({json: []})
  })
  await page.goto('/admin')
  await goToAdminView(page, '面板管理')
}

test('添加面板后手动测试、停用、移除，敏感输入不回填', async ({page}) => {
  let record: Panel | undefined
  let checks = 0
  const token = randomUUID()
  const privatePath = randomUUID()
  const baseUrl = initial.origin + '/' + privatePath + '/'
  await page.route('**/api/admin/panels**', route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (request.method() === 'GET') return route.fulfill({json: record ? [record] : []})
    const body = request.postDataJSON()
    expect(body.revision).toBe(record?.revision ?? 0)
    if (path === panels) {
      expect(body.token === token && body.baseUrl === baseUrl).toBe(true)
      record = {...initial}
    } else if (path.endsWith('/check')) {
      checks++
      record = {...initial, revision: 2, checkStatus: 'online', checkedAt: '2026-08-10T10:12:23Z', latencyMs: 82,
        snapshot: {panelVersion: '3.13.0', xrayState: 'running', xrayVersion: '26.3', uptimeSeconds: 93800,
          cpuPercent: 12.4, memoryPercent: 60.2}}
    } else if (path.endsWith('/remove')) {
      expect(body).toEqual({revision: 3, reason: '移除测试配置'})
      record = undefined
      return route.fulfill({json: {message: '已移除'}})
    } else {
      expect(body as PanelInput).toEqual({name: initial.name, revision: 2, enabled: false, reason: '暂停测试'})
      record = {...initial, enabled: false, revision: 3}
    }
    return route.fulfill({json: record})
  })
  await admin(page)
  const input = (name: string) => page.getByLabel(name, {exact: true})
  const button = (name: string) => page.getByRole('button', {name, exact: true})
  await button('添加面板').click()
  await input('面板名称').fill(initial.name)
  await input('面板地址').fill(baseUrl)
  await input('API 令牌').fill(token)
  await input('操作原因').fill('新增主控')
  await button('保存面板').click()
  await expect(page.getByText('未测试', {exact: true})).toBeVisible()
  await button('刷新').click()
  await expect(page.getByText(initial.origin, {exact: true})).toBeVisible()
  expect(checks).toBe(0)
  await button('测试连接').click()
  await expect(page.getByText('连接正常')).toBeVisible()
  await expect(page.getByText('12.4%')).toBeVisible()
  await expect(page.getByText('1 天 2 小时')).toBeVisible()
  for (const width of [320, 390, 740, 881, 1010, 1440]) {
    await page.setViewportSize({width, height: 930})
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  }
  await button('编辑').click()
  await expect(input('面板地址')).toHaveValue('')
  await expect(input('API 令牌')).toHaveValue('')
  const html = await page.content()
  expect(html.includes(token) || html.includes(privatePath)).toBe(false)
  await input('面板地址').fill('https://example.org')
  await input('操作原因').fill('修改主控')
  await button('保存修改').click()
  await expect(page.getByRole('alert')).toHaveText('修改地址需重新填写 API 令牌')
  await page.keyboard.press('Escape')
  await button('停用').click()
  await input('操作原因').fill('暂停测试')
  await button('确认停用面板').click()
  await expect(button('测试连接')).toBeDisabled()
  await expect(page.getByText('12.4%')).toHaveCount(0)
  await button('移除面板').click()
  await input('操作原因').fill('移除测试配置')
  await button('确认移除面板').click()
  await expect(page.getByText('添加首个 3X-UI 面板')).toBeVisible()
  expect(checks).toBe(1)
})

test('检测失败可见，发生版本冲突时禁止覆盖并允许重新载入', async ({page}) => {
  let panel = {...initial}
  await page.route('**/api/admin/panels**', route => {
    const request = route.request()
    if (request.method() === 'GET') return route.fulfill({json: [panel]})
    if (request.url().endsWith('/check')) {
      panel = {...initial, checkStatus: 'denied', latencyMs: 45, checkedAt: '2026-08-10T10:12:23Z', revision: 2}
      return route.fulfill({json: panel})
    }
    panel = {...initial, revision: 3, name: '更新后的面板'}
    return route.fulfill({status: 409, json: {code: 'panel_conflict', message: '请重新载入'}})
  })
  await admin(page)
  const button = (name: string) => page.getByRole('button', {name, exact: true})
  await button('测试连接').click()
  await expect(page.getByRole('alert')).toContainText('认证失败')
  await button('编辑').click()
  await page.getByLabel('面板名称').fill('其他面板')
  await page.getByLabel('操作原因').fill('修改名称')
  await button('保存修改').click()
  await expect(button('保存修改')).toBeDisabled()
  await button('重新载入列表').click()
  await expect(page.getByRole('heading', {name: '更新后的面板'})).toBeVisible()
})
