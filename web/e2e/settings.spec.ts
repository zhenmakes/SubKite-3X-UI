// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { adminURL } from './portals'
import { goToAdminView } from './admin-nav'
import { expect, test } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import type { AdminSettings, SiteSettings, UpdateSettingsRequest } from '../src/api/client'

const setup = {initialized: true, database: 'sqlite', tokenRequired: false, webSetupAllowed: false}
const initial: SiteSettings = {siteName: 'SubKite', logoUrl: '', registrationEnabled: true, orderingPaused: false}

test('保存站点、下单、SMTP 和注册设置，处理版本冲突并拒绝复用其他服务器的密码', async ({page}) => {
  let site = initial
  let settings: AdminSettings = {...site, revision: 1, smtp: {
    enabled: false, username: '', hasPassword: false, host: '', port: 587, fromAddress: '', tlsMode: 'starttls',
  }}
  let loggedIn = true, conflict = false, posts = 0
  const password = randomUUID()
  const user = {id: randomUUID(), email: 'settings@example.org', role: 'admin'}
  await page.route(url => url.pathname.startsWith('/api/'), route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path === '/api/setup') return route.fulfill({json: setup})
    if (path === '/api/site') return route.fulfill({json: site})
    if (path === '/api/auth/logout') {
      loggedIn = false
      return route.fulfill({json: {message: 'ok'}})
    }
    if (path === '/api/me') return route.fulfill(loggedIn ? {json: user} : {status: 401, json: {}})
    if (path === '/api/admin/overview') return route.fulfill({json: {
      database: 'sqlite', users: 0, disabledUsers: 0, orders: 0, paidOrders: 0, revenueMinor: '0',
      activeSubscriptions: 0, attentionOrders: 0, activePlans: 0,
    }})
    if (path === '/api/admin/mail') return route.fulfill({json: {templates: [], deliveries: []}})
    if (path !== '/api/admin/settings') return route.fulfill({json: []})
    if (request.method() === 'POST') {
      posts++
      const {siteName, logoUrl, registrationEnabled, orderingPaused, revision, smtp} = request.postDataJSON() as UpdateSettingsRequest
      expect(revision).toBe(settings.revision)
      expect(typeof orderingPaused).toBe('boolean')
      expect(smtp).not.toHaveProperty('hasPassword')
      if (posts === 1) expect(smtp.password === password).toBe(true)
      else expect(smtp).not.toHaveProperty('password')
      if (conflict) {
        site = {...site, siteName: '另一个管理员的设置', orderingPaused: true}
        settings = {...settings, ...site, revision: revision + 1}
        return route.fulfill({status: 409, json: {code: 'settings_conflict', message: '已更新'}})
      }
      site = {siteName, logoUrl, registrationEnabled, orderingPaused: orderingPaused ?? site.orderingPaused}
      const {enabled, host, port, tlsMode, username, fromAddress} = smtp
      settings = {...site, revision: revision + 1, smtp: {enabled, host, port, tlsMode, username, fromAddress,
        hasPassword: !smtp.clearPassword && (!!smtp.password || settings.smtp.hasPassword)}}
    }
    return route.fulfill({json: settings})
  })
  await page.goto(adminURL + '/admin')
  await goToAdminView(page, '系统设置')
  const save = page.getByRole('button', {name: '保存设置'})
  const input = (name: string) => page.getByLabel(name, {exact: true})
  await expect(input('站点名称')).toHaveValue('SubKite')
  const pause = page.getByRole('switch', {name: '暂停下单'})
  await expect(pause).not.toBeChecked()
  await pause.check()
  await expect(pause).toHaveAccessibleDescription(/保存后，用户无法新购、续费或加购流量。待处理订单仍可取消，已开通的权益继续交付。/)
  for (const width of [320, 390, 740, 881, 1010, 1440]) {
    await page.setViewportSize({width, height: 930})
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  }
  await input('站点名称').fill('云端订阅')
  await input('Logo 地址').fill('/mark.svg?custom')
  await input('开放注册').uncheck()
  await input('启用 SMTP').check()
  await input('操作原因').fill('调整站点')
  await save.click()
  await expect(page.getByText('请输入 SMTP 主机')).toBeVisible()
  expect(posts).toBe(0)
  await input('SMTP 主机').fill('smtp.example.org')
  await input('发件邮箱').fill('sender@example.org')
  await input('用户名').fill('sender')
  await input('SMTP 密码').fill(password)
  await save.click()
  await expect(page.getByText('设置已保存')).toBeVisible()
  expect(settings.orderingPaused).toBe(true)
  await expect(pause).toBeChecked()
  await expect(page).toHaveTitle('云端订阅 管理后台')
  const logo = page.getByRole('link', {name: '云端订阅 管理后台', exact: true})
  await expect(logo.locator('img')).toHaveAttribute('src', '/mark.svg?custom')
  await expect(input('SMTP 密码')).toHaveValue('')
  await expect(input('操作原因')).toHaveValue('')
  await input('SMTP 主机').fill('new.example.org')
  await input('操作原因').fill('切换主机')
  await save.click()
  await expect(page.getByText(/连接信息已更改/)).toBeVisible()
  await input('用户名').fill('')
  await input('清除已存密码').check()
  await save.click()
  await expect(input('清除已存密码')).toHaveCount(0)
  expect(settings.smtp.hasPassword).toBe(false)
  expect(settings.orderingPaused).toBe(true)
  await pause.uncheck()
  await expect(pause).toHaveAccessibleDescription(/保存后，用户可以新购、续费和加购流量。/)
  await input('操作原因').fill('恢复下单')
  await save.click()
  await expect(page.getByText('设置已保存')).toBeVisible()
  expect(settings.orderingPaused).toBe(false)
  await expect(pause).not.toBeChecked()
  conflict = true
  await input('站点名称').fill('我的草稿')
  await input('操作原因').fill('测试冲突')
  await save.click()
  await expect(input('站点名称')).toHaveValue('我的草稿')
  await page.getByRole('button', {name: '重新载入'}).click()
  await expect(input('站点名称')).toHaveValue('另一个管理员的设置')
  await expect(pause).toBeChecked()
  await expect(page).toHaveTitle('另一个管理员的设置 管理后台')
  await page.getByRole('button', {name: '退出登录'}).click()
  await expect(page.getByRole('heading', {name: '登录管理后台'})).toBeVisible()
  await expect(page.getByRole('button', {name: '注册'})).toHaveCount(0)
  await expect(page.getByRole('button', {name: '登录', exact: true})).toBeVisible()
  await expect(page.getByRole('button', {name: '立即注册'})).toHaveCount(0)
})

test('访客遇到注册关闭时，撤下过期的注册入口并保留登录', async ({page}) => {
  let registrationEnabled = true
  await page.route(url => url.pathname.startsWith('/api/'), route => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/setup') return route.fulfill({json: setup})
    if (path === '/api/me') return route.fulfill({status: 401, json: {}})
    if (path === '/api/site') return route.fulfill({json: {...initial, registrationEnabled}})
    if (path === '/api/auth/register') {
      registrationEnabled = false
      return route.fulfill({status: 403, json: {code: 'registration_closed', message: '已关闭注册'}})
    }
    return route.fulfill({json: []})
  })
  await page.goto('/')
  await page.getByRole('button', {name: '注册'}).click()
  await page.getByLabel('邮箱地址').fill('guest@example.org')
  await page.getByPlaceholder('至少 8 个字符').fill(randomUUID())
  await page.getByRole('button', {name: '注册并登录'}).click()
  await expect(page.getByRole('heading', {name: '注册已关闭'})).toBeVisible()
  await page.getByRole('button', {name: '去登录'}).click()
  await expect(page.getByRole('heading', {name: '登录 SubKite'})).toBeVisible()
  await expect(page.getByRole('button', {name: '立即注册'})).toHaveCount(0)
})
