// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, type Locator, type Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import { resolve } from 'node:path'
import { test, submitAndGrant } from './grant'
import { adminURL } from './portals'
import { expectApi } from './api-check'
import type { AdminPlan, Model, Order, Subscription } from '../src/api/client'

async function typePassword(field: Locator, password: string) {
  try {
    await field.fill(password, {timeout: 5_000})
  } catch {
    throw new Error('密码输入框不可用')
  }
}

async function capture(page: Page, name: string) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
  await page.evaluate(() => document.fonts.ready)
  await page.screenshot({
    path: resolve('../.local', name + '.png'), fullPage: true, animations: 'disabled',
    mask: [page.locator('.account-name'), page.locator('.subscription .mono')],
    maskColor: '#e4ebf7',
  })
}

async function linkStatus(page: Page, address: string) {
  return page.evaluate(async value => {
    try {
      const url = new URL(value)
      if (url.origin !== location.origin || !url.pathname.startsWith('/sub/')) return 0
      const response = await fetch(url, {credentials: 'omit', cache: 'no-store', redirect: 'error'})
      if (!response.ok) return response.status
      const body = await response.text()
      return body.includes('PROXY') && body.includes('DIRECT') ? 200 : -1
    } catch { return 0 }
  }, address)
}

test('套餐页在移动端布局完整', async ({page}) => {
  await page.setViewportSize({width: 390, height: 844})
  await page.goto('/')
  await expect(page).toHaveTitle('SubKite 订阅中心')
  await expect(page.getByRole('link', {name: 'SubKite 订阅中心'})).toBeVisible()
  await expect(page.getByRole('button', {name: '立即订阅'})).toBeEnabled()
  await capture(page, 'mobile')
  await page.getByRole('button', {name: '立即订阅'}).click()
  await expect(page.getByRole('dialog', {name: '登录 SubKite'})).toBeVisible()
  await page.getByRole('button', {name: '关闭'}).click()
  await page.getByRole('link', {name: '我的订阅'}).click()
  await expect(page.getByText('登录后查看账户信息')).toBeVisible()
})

test('未接入渠道时用户无法自助入账或赠送，仍可取消待处理订单', async ({page}) => {
  const headers = {'X-Requested-With': 'XMLHttpRequest'}
  const data = {email: randomUUID() + '@example.test', password: randomUUID()}
  await expectApi('注册用户', page.request.post('/api/auth/register', {headers, data}))
  const {id} = await expectApi<Order>('创建订单', page.request.post('/api/orders', {
    headers, data: {kind: 'purchase', planId: 'duo', requestId: randomUUID()},
  }))
  const path = '/api/orders/' + id
  const grant = '/api/admin/orders/' + id + '/grant'
  for (const url of [path + '/pay', '/api/demo/receipt', grant, adminURL + '/api/admin/orders/' + id + '/provision']) {
    expect((await page.request.post(url, {headers, data: {}})).status()).toBe(404)
  }
  await expectApi('检查管理权限', page.request.post(adminURL + grant, {
    headers, data: {reason: '用户无权赠送', xuiDelivery: false},
  }), 401)
  await page.goto('/orders')
  await expect(page.getByRole('button', {name: /支付|赠送/})).toHaveCount(0)
  await page.getByRole('button', {name: '详情'}).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('待处理')
  await expect(dialog).toContainText('暂未开放在线支付')
  await expect(dialog.getByRole('button', {name: /支付|赠送/})).toHaveCount(0)
  await dialog.getByRole('button', {name: '取消订单'}).click()
  await expect(dialog).toContainText('已取消')
  await expect(expectApi('查询订阅', page.request.get('/api/subscriptions'))).resolves.toEqual([])
})

test('周期套餐跨注册保留季付，获赠流量包后年付续费只延长期限', async ({page, grantAdmin}) => {
  const headers = {'X-Requested-With': 'XMLHttpRequest'}
  const data: Model['PlanInput'] = {
    name: '验收周期-' + randomUUID().slice(0, 8), days: 0, priceMinor: '1200', quotaBytes: '10737418240',
    periods: [{months: 1, priceMinor: '1200'}, {months: 3, priceMinor: '3201'}, {months: 12, priceMinor: '11900'}],
    topupMinor: '300', topupBytes: '1073741824', active: true, autoDelivery: false, reason: '隔离环境验收',
  }
  const created = await expectApi<AdminPlan>('创建周期套餐', grantAdmin.post('/api/admin/plans', {headers, data}))
  const modal = page.getByRole('dialog')
  const grant = async () => {
    await submitAndGrant(page, grantAdmin)
    await modal.getByRole('link', {name: '查看我的订阅'}).click()
    await expect(page.getByRole('button', {name: '续费'})).toBeVisible()
    const [sub] = await expectApi<Subscription[]>('查询订阅', page.request.get('/api/subscriptions'))
    return sub
  }
  try {
    await page.goto('/')
    await page.getByRole('button', {name: new RegExp(data.name)}).click()
    await page.getByText('季付', {exact: true}).click()
    await page.getByRole('button', {name: '立即订阅'}).click()
    await modal.getByRole('button', {name: '立即注册'}).click()
    await modal.getByRole('textbox', {name: '邮箱地址'}).fill(randomUUID() + '@example.test')
    await typePassword(modal.locator('input[type=password]'), randomUUID())
    await modal.getByRole('button', {name: '注册并登录'}).click()
    await expect(modal.getByRole('radio', {name: '季付'})).toBeChecked()
    await expect(modal).toContainText('¥32.01')
    const purchase = await grant()
    expect(purchase.monthlyQuotaBytes).toBe(data.quotaBytes)
    expect(purchase.nextResetAt).toBeTruthy()
    await page.getByRole('button', {name: '加购流量'}).click()
    const topup = await grant()
    expect(topup).toMatchObject({expiresAt: purchase.expiresAt, totalBytes: '11811160064'})
    await page.getByRole('button', {name: '续费'}).click()
    await modal.getByText('年付', {exact: true}).click()
    await expect(modal).toContainText('¥119.00')
    const renewal = await grant()
    expect(renewal).toMatchObject({totalBytes: topup.totalBytes, nextResetAt: purchase.nextResetAt})
    expect(Date.parse(renewal.expiresAt)).toBeGreaterThan(Date.parse(purchase.expiresAt))
  } finally {
    await expectApi('下架周期套餐', grantAdmin.post('/api/admin/plans/' + created.id, {
      headers, data: {...data, active: false, revision: created.revision},
    }))
  }
})

test('注册、获赠权益、获取订阅、重置与退出', async ({page, grantAdmin}) => {
  const email = 'ui-' + randomUUID() + '@example.test'
  const password = randomUUID()
  const modal = page.getByRole('dialog')
  const inside = (name: string) => modal.getByRole('button', { name, exact: true })
  await page.goto('/')
  await expect(page.getByRole('button', { name: '立即订阅' })).toBeEnabled()
  const catalog = page.getByRole('group', {name: '选择套餐'})
  if (await catalog.isVisible()) await catalog.getByRole('button', {name: /双线畅享/}).click()
  await capture(page, 'desktop')
  await page.getByRole('button', { name: '立即订阅' }).click()
  await inside('立即注册').click()
  await expect(modal.getByRole('heading', {name: '创建 SubKite 账号'})).toBeVisible()
  await modal.getByRole('textbox', {name: '邮箱地址'}).fill(email)
  await typePassword(modal.locator('input[type=password]'), password)
  await inside('注册并登录').click()
  await submitAndGrant(page, grantAdmin)
  await modal.getByRole('link', {name: '查看我的订阅'}).click()
  await expect(page.getByRole('button', {name: '获取订阅链接'})).toBeVisible()
  await capture(page, 'account')

  async function issue(label: string) {
    await page.getByRole('button', {name: label, exact: true}).click()
    await typePassword(modal.locator('input[type=password]'), password)
    await inside(label).click()
    await expect(inside('复制链接')).toBeVisible()
    const value = await modal.getByRole('textbox', {name: '订阅链接'}).inputValue()
    await inside('关闭').click()
    return value
  }

  const first = await issue('获取订阅链接')
  expect(await linkStatus(page, first)).toBe(200)
  const second = await issue('重置订阅链接')
  expect(first !== second).toBe(true)
  expect([401, 403, 404, 410]).toContain(await linkStatus(page, first))
  expect(await linkStatus(page, second)).toBe(200)
  for (const [label, quota] of [['加购流量', '120 GiB'], ['续费', '220 GiB']]) {
    await page.getByRole('button', {name: label, exact: true}).click()
    await submitAndGrant(page, grantAdmin)
    await modal.getByRole('link', {name: '查看我的订阅'}).click()
    await expect(page.getByText(quota, {exact: true})).toBeVisible()
    expect(await linkStatus(page, second)).toBe(200)
  }
  await page.getByRole('button', {name: '续费'}).click()
  await inside('提交订单').click()
  await inside('取消订单').click()
  await expect(modal.getByText('已取消', {exact: true})).toBeVisible()
  await inside('关闭').click()
  await page.getByRole('link', {name: '订单记录'}).click()
  await expect(page.getByText('已交付', {exact: true})).toHaveCount(3)
  await expect(page.getByRole('row').filter({hasText: '管理员赠送'})).toHaveCount(3)
  await expect(page.getByText('已取消', {exact: true})).toHaveCount(1)
  await page.getByRole('button', {name: '退出登录'}).click()
  await expect(page.getByText('登录后查看账户信息')).toBeVisible()
  await page.locator('.site-header').getByRole('button', {name: '登录', exact: true}).click()
  await modal.getByRole('textbox', {name: '邮箱地址'}).fill(email)
  await typePassword(modal.locator('input[type=password]'), password)
  await inside('登录').click()
  await expect(page.getByText('已交付', {exact: true})).toHaveCount(3)
  await page.getByRole('button', {name: '退出登录'}).click()
  await expect(page.getByText('登录后查看账户信息')).toBeVisible()
})
