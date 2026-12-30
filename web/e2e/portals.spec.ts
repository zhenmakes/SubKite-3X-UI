// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { randomUUID } from 'node:crypto'
import { expect, test } from '@playwright/test'
import { adminURL, userURL } from './portals'

test('用户首次打开只见等待提示，安装完成后可进入选购页', async ({page}) => {
  let ready = false, setups = 0
  await page.route('/api/site', route => route.fulfill({json: {
    siteName: 'SubKite', logoUrl: '', initialized: ready, registrationEnabled: true, orderingPaused: false,
  }}))
  await page.route('/api/setup', route => { setups++; return route.abort() })
  await page.goto('/')
  await expect(page.getByRole('heading', {name: '站点尚未初始化'})).toBeVisible()
  await expect(page.getByLabel('管理员邮箱')).toHaveCount(0)
  ready = true
  await page.getByRole('button', {name: '重新检查'}).click()
  await expect(page.getByRole('region', {name: '套餐详情'})).toBeVisible()
  expect(setups).toBe(0)
})

test('同一浏览器分别登录前后台，两端互相隔离且独立退出', async ({page, context}) => {
  const email = process.env.SUBKITE_TEST_ADMIN_EMAIL
  const password = process.env.SUBKITE_TEST_ADMIN_PASSWORD
  test.skip(!email || !password, '隔离测试管理员未配置')
  if (!email || !password) return
  const api = page.request
  const headers = {'X-Requested-With': 'XMLHttpRequest'}
  const customer = {email: randomUUID() + '@example.test', password: randomUUID()}
  const login = (origin: string, data: {email: string, password: string}) => api.post(origin + '/api/auth/login', {headers, data})
  const logout = (origin: string) => api.post(origin + '/api/auth/logout', {headers})
  const me = (origin: string) => api.get(origin + '/api/me')
  for (const path of ['/admin', '/admin.html', '/api/admin/overview', '/api/setup']) {
    expect((await api.get(userURL + path)).status()).toBe(404)
  }
  for (const path of ['/orders', '/index.html', '/api/plans', '/api/subscriptions']) {
    expect((await api.get(adminURL + path)).status()).toBe(404)
  }
  expect((await api.post('/api/auth/register', {headers, data: customer})).ok()).toBe(true)
  expect((await login(adminURL, customer)).status()).toBe(401)
  expect((await login(userURL, {email, password})).status()).toBe(401)
  expect((await me(adminURL)).status()).toBe(401)
  expect((await login(adminURL, {email, password})).ok()).toBe(true)
  const staff = await context.newPage()
  await page.goto('/orders')
  await staff.goto(adminURL + '/')
  await expect(page.getByRole('heading', {name: '订单记录'})).toBeVisible()
  await expect(page.getByRole('link', {name: '运营总览'})).toHaveCount(0)
  await expect(staff.getByRole('link', {name: '运营总览'})).toHaveAttribute('aria-current', 'page')
  await expect(staff.getByRole('heading', {name: '运营总览', level: 1})).toBeVisible()
  await expect(staff.getByRole('link', {name: '选购套餐'})).toHaveCount(0)
  expect((await api.get(userURL + '/api/admin/overview')).status()).toBe(404)
  expect((await api.get(adminURL + '/api/orders')).status()).toBe(404)
  await staff.getByRole('button', {name: '退出登录'}).click()
  await expect(staff.getByRole('heading', {name: '登录管理后台'})).toBeVisible()
  expect((await me(adminURL)).status()).toBe(401)
  expect((await (await me(userURL)).json()).role).toBe('user')
  expect((await login(adminURL, {email, password})).ok()).toBe(true)
  expect((await logout(userURL)).ok()).toBe(true)
  expect((await me(userURL)).status()).toBe(401)
  expect((await (await me(adminURL)).json()).role).toBe('admin')
  expect((await logout(adminURL)).ok()).toBe(true)
})
