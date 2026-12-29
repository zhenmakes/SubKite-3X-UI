// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, test, type Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import type { BrowserSession } from '../src/api/client'
import { expectApi, type SessionCheck } from './api-check'

async function fillPassword(page: Page, label: string, password: string) {
  try { await page.getByLabel(label, {exact: true}).fill(password, {timeout: 5000}) }
  catch { throw new Error(label + '输入框不可用') }
}

test('退出指定及其他会话，改密后仅当前浏览器保持登录并收到通知', async ({page, browser, baseURL}) => {
  const headers = {'X-Requested-With': 'XMLHttpRequest'}
  const email = randomUUID() + '@example.test'
  const password = randomUUID(), newPassword = randomUUID()
  const other = await browser.newContext({baseURL, userAgent: 'Mozilla/5.0 (Android) Chrome/1.0'})
  const signIn = (value: string) => other.request.post('/api/auth/login', {headers, data: {email, password: value}})
  const button = (name: string) => page.getByRole('button', {name, exact: true})
  const entry = page.getByRole('link', {name: '账户安全', exact: true})
  const sessions = page.getByRole('region', {name: '登录会话'}).getByRole('article')
  const current = async (check: SessionCheck) => {
    const list = await expectApi<BrowserSession[]>(check, page.request.get('/api/me/sessions'))
    return list.find(session => session.current)?.id
  }
  try {
    await expectApi('注册用户', page.request.post('/api/auth/register', {headers, data: {email, password}}))
    await expectApi('登录其他设备', signIn(password))
    const original = await current('首次查询会话')
    expect(!!original).toBe(true)
    await page.goto('/')
    await entry.press('Enter')
    await expect(page.getByRole('heading', {name: '账户安全'})).toBeVisible()
    await expect(sessions).toHaveCount(2)
    await expect(sessions.first()).toContainText('当前浏览器')
    await expect(sessions.first().getByRole('button')).toHaveCount(0)
    await button('退出此会话').click()
    await page.keyboard.press('Escape')
    await expect(sessions).toHaveCount(2)
    for (const action of ['退出此会话', '退出其他会话']) {
      await button(action).click()
      await button('确认退出').click()
      await expect(page.getByRole('dialog')).toBeHidden()
      await expect(sessions).toHaveCount(1)
      await expect(button('退出其他会话')).toBeDisabled()
      await expectApi('检查登录状态', other.request.get('/api/me'), 401)
      await expectApi('登录其他设备', signIn(password))
      await button('刷新').click()
      await expect(sessions).toHaveCount(2)
    }
    await fillPassword(page, '当前密码', randomUUID())
    await fillPassword(page, '新密码', newPassword)
    await fillPassword(page, '确认新密码', newPassword + 'x')
    await button('保存新密码').click()
    await expect(page.getByRole('alert')).toHaveText('两次输入的新密码不一致')
    await fillPassword(page, '确认新密码', newPassword)
    await button('保存新密码').click()
    await expect(page.getByRole('alert')).toHaveText('当前密码不正确')
    expect(await current('改密失败后查询会话') === original).toBe(true)
    await expectApi('检查登录状态', other.request.get('/api/me'))
    await fillPassword(page, '当前密码', password)
    await button('保存新密码').click()
    await expect(page.getByText(/密码已更新/)).toBeVisible()
    await expect(sessions).toHaveCount(1)
    const cleared = await page.locator('input[type=password]').evaluateAll(inputs =>
      inputs.length === 3 && inputs.every(input => !(input as HTMLInputElement).value))
    expect(cleared).toBe(true)
    const renewed = await current('改密成功后查询会话')
    expect(!!renewed && renewed !== original).toBe(true)
    await expectApi('检查登录状态', other.request.get('/api/me'), 401)
    await expectApi('登录其他设备', signIn(password), 401)
    await expectApi('登录其他设备', signIn(newPassword))
    await page.getByRole('link', {name: /站内通知/}).click()
    await page.getByRole('article', {name: '登录密码已修改'}).getByRole('link', {name: '查看账户安全'}).click()
    await expect(sessions).toHaveCount(2)
    await button('退出登录').click()
    await expect(page.getByRole('heading', {name: '登录后查看账户信息'})).toBeVisible()
    await expect(entry).toHaveCount(0)
    await expect(page.locator('input[type=password]')).toHaveCount(0)
  } finally {
    await other.close()
  }
})

test('会话到期后自动刷新，撤销已退出会话后重新加载，登录失效时清空表单', async ({page}) => {
  const base: BrowserSession = {
    id: 'current', current: true, device: 'Windows · Chrome',
    createdAt: '2026-09-05T09:00:00Z', expiresAt: new Date(Date.now() + 180_000).toISOString(),
  }
  const other = {...base, id: 'stale', current: false, device: '未知设备'}
  let expires = 0, stale = true, signedIn = true
  await page.route('/api/**', route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path === '/api/setup') return route.fulfill({json: {initialized: true, database: 'sqlite'}})
    if (path === '/api/site') return route.fulfill({json: {siteName: 'SubKite', logoUrl: '', registrationEnabled: true}})
    if (!signedIn) return route.fulfill({status: 401, json: {code: 'unauthorized', message: '请登录'}})
    if (path === '/api/me') return route.fulfill({json: {id: 'sample', role: 'admin', email: 'x'.repeat(60) + '@example.test'}})
    if (path === '/api/notifications/unread') return route.fulfill({json: {unreadCount: 100}})
    if (path === '/api/me/sessions') {
      if (!expires) expires = Date.now() + 2200
      const sessions = [base]
      if (stale) sessions.push(other)
      if (Date.now() < expires) sessions.push({...other, id: 'soon', device: 'iOS · Safari', expiresAt: new Date(expires).toISOString()})
      return route.fulfill({json: sessions})
    }
    if (path === '/api/me/sessions/stale/revoke') {
      expect(request.method()).toBe('POST')
      expect(request.postData()).toBeNull()
      stale = false
      return route.fulfill({status: 404, json: {code: 'not_found', message: '不存在'}})
    }
    return route.fulfill({status: 400, json: {message: '意外请求'}})
  })
  await page.goto('/security')
  const button = (name: string) => page.getByRole('button', {name, exact: true})
  const expiring = page.getByRole('article', {name: 'iOS · Safari'})
  await expect(expiring).toBeVisible()
  for (const width of [1440, 1100, 960, 881, 768, 390, 320]) {
    await page.setViewportSize({width, height: 840})
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  }
  await button('外观主题').click()
  await page.getByRole('menuitemradio', {name: '浅色'}).click()
  await expect(expiring).toHaveCount(0)
  await button('退出此会话').press('Enter')
  await button('确认退出').press('Enter')
  await expect(page.getByRole('alert')).toContainText('此会话已过期或已退出')
  await expect(page.getByRole('article')).toHaveCount(1)
  await fillPassword(page, '当前密码', randomUUID())
  signedIn = false
  await button('刷新').click()
  await expect(page.getByRole('heading', {name: '登录后查看账户信息'})).toBeVisible()
  await expect(page.locator('input[type=password]')).toHaveCount(0)
  await expect(page.getByRole('article')).toHaveCount(0)
})
