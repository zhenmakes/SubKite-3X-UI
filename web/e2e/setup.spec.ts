// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { adminURL } from './portals'
import { goToAdminView } from './admin-nav'
import { expect, test, type Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import type { components } from '../src/api/schema'

test.use({baseURL: adminURL})

const initial: components['schemas']['SetupStatus'] = {
  initialized: false, database: 'sqlite', tokenRequired: false, webSetupAllowed: true,
}
const admin = {id: randomUUID(), email: 'first@example.org', role: 'admin'}

async function fillAccount(page: Page, password: string) {
  await page.getByLabel('管理员邮箱').fill(admin.email)
  await page.getByLabel('密码', {exact: true}).fill(password)
  await page.getByLabel('确认密码').fill(password)
}

test('首次安装校验密码，自动进入后台，刷新后不再显示向导', async ({page}) => {
  const password = randomUUID()
  let installed = false
  let posts = 0
  const requests: string[] = []
  await page.route('/api/**', route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    requests.push(path)
    if (path === '/api/setup') {
      if (request.method() === 'POST') {
        posts++
        expect(request.postDataJSON()).toEqual({email: admin.email, password})
        installed = true
        return route.fulfill({json: admin})
      }
      return route.fulfill({json: {...initial, initialized: installed, webSetupAllowed: !installed}})
    }
    if (path === '/api/me') return route.fulfill({json: admin})
    if (path === '/api/admin/audit' || path === '/api/admin/audit/search') {
      const items = [{
        id: '1', subject: admin.id, actor: admin.email, createdAt: new Date().toISOString(),
        action: 'admin.created', detail: 'web',
      } satisfies components['schemas']['AuditEntry']]
      return route.fulfill({json: path.endsWith('/search') ? {items, nextBefore: ''} : items})
    }
    if (path === '/api/admin/overview') return route.fulfill({json: {
      database: 'sqlite', users: 0, disabledUsers: 0, orders: 0, paidOrders: 0, revenueMinor: '0',
      activeSubscriptions: 0, attentionOrders: 0, activePlans: 0,
    } satisfies components['schemas']['AdminOverview']})
    return route.fulfill({json: []})
  })
  await page.goto('/')
  await expect(page.getByText('SQLite 数据库已就绪')).toBeVisible()
  await expect(page.getByLabel('安装令牌')).toHaveCount(0)
  await expect(page.getByRole('navigation')).toHaveCount(0)
  expect(requests.every(path => path === '/api/setup')).toBe(true)
  for (const width of [320, 390, 720, 721, 1024, 1440]) {
    await page.setViewportSize({width, height: 800})
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  }
  await page.getByRole('button', {name: '外观主题'}).press('ArrowDown')
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('Enter')
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light')
  await page.keyboard.press('Tab')
  await expect(page.getByLabel('管理员邮箱')).toBeFocused()
  await fillAccount(page, password)
  const confirm = page.getByLabel('确认密码')
  await confirm.fill(password + 'x')
  await confirm.press('Enter')
  await expect(page.getByRole('alert')).toHaveText('两次输入的密码不一致')
  await expect(confirm).toBeFocused()
  expect(posts).toBe(0)
  await confirm.fill(password)
  await confirm.press('Enter')
  await expect(page).toHaveURL(/\/admin$/)
  const overview = page.getByRole('link', {name: '运营总览', exact: true})
  await expect(overview).toHaveAttribute('aria-current', 'page')
  await page.reload()
  await expect(overview).toHaveAttribute('aria-current', 'page')
  await expect(page.getByRole('heading', {name: '运营总览', level: 1})).toBeVisible()
  await expect(page.getByLabel('管理员邮箱')).toHaveCount(0)
  await goToAdminView(page, '审计日志')
  await expect(page.getByText('网页安装向导').first()).toBeVisible()
  expect(posts).toBe(1)
})

test('读取失败和禁止网页安装可重试，令牌错误可纠正，其他管理员已完成安装时关闭向导', async ({page}) => {
  const password = randomUUID(), token = randomUUID()
  let offline = true
  const status = {...initial, database: 'postgres', webSetupAllowed: false}
  await page.route('/api/**', route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path === '/api/me') return route.fulfill({status: 401, json: {}})
    if (path !== '/api/setup') return route.fulfill({json: []})
    if (offline) return route.abort()
    if (request.method() === 'GET') return route.fulfill({json: status})
    if (request.postDataJSON().token !== token) {
      return route.fulfill({status: 403, json: {code: 'invalid_token', message: '安装令牌无效'}})
    }
    expect(request.postDataJSON()).toEqual({email: admin.email, password, token})
    status.initialized = true
    return route.fulfill({status: 409, json: {code: 'setup_complete', message: '安装已完成'}})
  })
  await page.setViewportSize({width: 390, height: 840})
  await page.goto('/admin')
  await expect(page.getByRole('heading', {name: '无法读取安装状态'})).toBeVisible()
  offline = false
  await page.getByRole('button', {name: '重试'}).click()
  await expect(page.getByText('PostgreSQL 数据库已就绪')).toBeVisible()
  await expect(page.getByRole('heading', {name: '当前入口不允许安装'})).toBeVisible()
  await expect(page.getByLabel('管理员邮箱')).toHaveCount(0)
  status.webSetupAllowed = true
  status.tokenRequired = true
  await page.getByRole('button', {name: '重新检查'}).click()
  await fillAccount(page, password)
  const submit = page.getByRole('button', {name: '完成安装并进入后台'})
  await submit.click()
  await expect(page.getByRole('alert')).toHaveText('请输入安装令牌')
  await page.getByLabel('安装令牌').fill(randomUUID())
  await submit.click()
  await expect(page.getByRole('alert')).toHaveText('安装令牌无效')
  await page.getByLabel('安装令牌').fill(token)
  await submit.click()
  await expect(page.getByRole('heading', {name: '登录管理后台'})).toBeVisible()
  await expect(page.getByLabel('安装令牌')).toHaveCount(0)
})
