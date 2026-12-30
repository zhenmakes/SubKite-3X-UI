// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { adminURL } from './portals'
import { grantLocal } from './grant'
import { goToAdminView, openAdminMenu } from './admin-nav'
import { expect, test } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import type { components } from '../src/api/schema'

type Subscription = components['schemas']['Subscription']

test('管理员仅操作本次测试创建的订阅，暂停后可恢复', async ({page, request}) => {
  const email = process.env.SUBKITE_TEST_ADMIN_EMAIL
  const password = process.env.SUBKITE_TEST_ADMIN_PASSWORD
  test.skip(!email || !password, '隔离测试管理员未配置')
  if (!email || !password) return
  const headers = { 'X-Requested-With': 'XMLHttpRequest' }
  const data = { email: randomUUID() + '@example.test', password: randomUUID() }
  expect((await request.post('/api/auth/register', {headers, data})).ok()).toBeTruthy()
  const order = await request.post('/api/orders', {headers, data: {kind:'purchase',planId:'duo',requestId:randomUUID()}})
  expect(order.ok()).toBeTruthy()
  await page.goto(adminURL + '/admin')
  await expect(page.getByRole('heading', {name: '登录管理后台'})).toBeVisible()
  const login = page.locator('form')
  await login.getByRole('textbox', {name:'邮箱地址'}).fill(email)
  try { await login.locator('input[type=password]').fill(password) }
  catch { throw new Error('管理员密码输入框不可用') }
  await login.getByRole('button', {name:'登录',exact:true}).click()
  await expect(page.getByRole('heading', {name: '运营总览', level: 1})).toBeVisible()
  const {subscriptionId: id} = await grantLocal(page.request, (await order.json()).id)
  const status = async () => {
    const response = await request.get('/api/subscriptions')
    const list: Subscription[] = await response.json()
    return list.find(x => x.id === id)?.status
  }
  await expect.poll(status).toBe('active')
  const dialog = page.getByRole('dialog')
  await goToAdminView(page, '订阅管理')
  const nav = page.getByRole('navigation', {name:'主导航'})
  await expect(nav).toBeInViewport()
  await page.getByRole('button', {name:'外观主题'}).click()
  await expect(page.getByRole('menu')).toBeInViewport({ratio: 1})
  await page.getByRole('menuitemradio', {name:'浅色'}).click()
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light')
  await page.getByRole('searchbox').fill(id)
  const row = page.getByRole('row').filter({hasText:id})
  for (const [action, expected] of [['暂停','paused'],['恢复','active']]) {
    if (action === '恢复') {
      await page.setViewportSize({width: 390, height: 844})
      await expect(nav).toBeHidden()
      await expect(page.getByRole('button', {name: '打开导航菜单'})).toBeVisible()
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    }
    await row.getByRole('button', {name:action}).click()
    await dialog.locator('textarea').fill('本地验收测试')
    await dialog.getByRole('button', {name:'确认'+action+'订阅'}).click()
    await dialog.getByRole('button', {name:'完成'}).click()
    await expect.poll(status).toBe(expected)
  }
  const menu = await openAdminMenu(page)
  await expect(menu.getByRole('link', {name: '订阅管理'})).toHaveAttribute('aria-current', 'page')
  await page.getByRole('button', {name:'退出登录'}).click()
  await expect(page.getByRole('heading', {name: '登录管理后台'})).toBeVisible()
})
