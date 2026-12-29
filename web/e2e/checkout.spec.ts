// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, test, type Locator, type Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import { resolve } from 'node:path'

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

test('注册、模拟付款、获取订阅、重置与退出', async ({page}) => {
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
  await inside('提交订单').click()
  await inside('模拟支付').click()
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
    await inside('提交订单').click()
    await inside('模拟支付').click()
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
