// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { adminURL } from './portals'
import { expect, test } from '@playwright/test'
import { randomUUID } from 'node:crypto'

test('后台显示数据库类型、禁用用户、恢复访问并查询审计', async ({page, request}) => {
  const email = process.env.SUBKITE_TEST_ADMIN_EMAIL
  const password = process.env.SUBKITE_TEST_ADMIN_PASSWORD
  test.skip(!email || !password, '隔离测试管理员未配置')
  const headers = {'X-Requested-With': 'XMLHttpRequest'}
  const target = { email: randomUUID() + '@example.test', password: randomUUID() }
  expect((await request.post('/api/auth/register', {headers, data: target})).ok()).toBe(true)
  expect((await request.get('/api/admin/overview')).status()).toBe(404)
  expect((await page.request.post(adminURL + '/api/auth/login', {headers, data: {email, password}})).ok()).toBe(true)
  await page.goto(adminURL + '/admin')
  const provider = process.env.SUBKITE_DB_DRIVER === 'sqlite' ? 'SQLite' : 'PostgreSQL'
  await expect(page.getByText('数据库 · ' + provider)).toBeVisible()
  await expect(page.getByText('累计模拟入账')).toBeVisible()
  for (const width of [1440, 1024, 390, 320]) {
    await page.setViewportSize({width, height: 840})
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  }
  await page.getByRole('button', {name:'用户管理'}).click()
  await page.getByRole('searchbox').fill(target.email)
  const row = page.getByRole('row').filter({hasText: target.email})
  const dialog = page.getByRole('dialog')
  const reason = '验收用户-' + randomUUID()
  for (const action of ['禁用', '启用']) {
    await row.getByRole('button', {name: action}).click()
    const submit = dialog.getByRole('button', {name: '确认' + action + '用户'})
    await expect(submit).toBeDisabled()
    await dialog.locator('textarea').fill(reason)
    await submit.click()
    await expect(dialog).toBeHidden()
    await expect(row.getByText(action === '禁用' ? '已禁用' : '正常')).toBeVisible()
    expect((await request.get('/api/me')).status()).toBe(401)
    const login = await request.post('/api/auth/login', {headers, data: target})
    expect(login.status()).toBe(action === '禁用' ? 401 : 200)
  }
  await page.getByRole('button', {name: '审计日志'}).click()
  await page.getByRole('searchbox').fill(reason)
  await expect(page.getByRole('row').filter({hasText: reason})).toHaveCount(2)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
})

test('套餐创建、修改和上下架，用户按套餐购买及续费', async ({page, browser, baseURL}) => {
  const email = process.env.SUBKITE_TEST_ADMIN_EMAIL
  const password = process.env.SUBKITE_TEST_ADMIN_PASSWORD
  test.skip(!email || !password, '隔离测试管理员未配置')
  const headers = {'X-Requested-With': 'XMLHttpRequest'}
  expect((await page.request.post(adminURL + '/api/auth/login', {headers, data: {email, password}})).ok()).toBe(true)
  await page.goto(adminURL + '/admin')
  await page.getByRole('button', {name:'套餐管理'}).click()
  await page.getByRole('button', {name:'新建套餐'}).click()
  const name = '验收双线-' + randomUUID().slice(0, 8)
  const dialog = page.getByRole('dialog')
  const field = (label: string) => dialog.getByRole('textbox', {name: label})
  await field('套餐名称').fill(name)
  await field('有效期').fill('15')
  await field('套餐价格').fill('30.98')
  await field('套餐流量').fill('70')
  await field('加购价格').fill('6')
  await field('加购流量').fill('13')
  await field('操作原因').fill('新增测试商品')
  await dialog.getByRole('button', {name:'创建套餐'}).click()
  await expect(dialog).toBeHidden()
  await page.getByRole('searchbox').fill(name)
  const row = page.getByRole('row').filter({hasText: name})
  await expect(row.getByText('已下架')).toBeVisible()
  await page.setViewportSize({width: 375, height: 790})
  await row.getByRole('button', {name:'编辑'}).click()
  await field('套餐价格').fill('35.99')
  await field('操作原因').fill('更新测试价格')
  await dialog.getByRole('button', {name:'保存修改'}).click()
  await expect(dialog).toBeHidden()
  await expect(row.getByText(/35\.99/)).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)

  async function toggle(action: string) {
    await row.getByRole('button', {name: action}).click()
    await dialog.locator('textarea').fill('验收上下架')
    await dialog.getByRole('button', {name: '确认' + action + '套餐'}).click()
    await expect(dialog).toBeHidden()
    await expect(row.getByText('已' + action)).toBeVisible()
  }
  const client = await browser.newContext({baseURL})
  const buyer = await client.newPage()
  const data = {email: randomUUID() + '@example.test', password: randomUUID()}
  expect((await buyer.request.post('/api/auth/register', {headers, data})).ok()).toBe(true)
  await toggle('上架')
  try {
    await buyer.goto('/')
    await buyer.getByRole('button', {name: new RegExp(name)}).click()
    await buyer.getByRole('button', {name:'立即订阅'}).click()
    await buyer.getByRole('button', {name:'提交订单'}).click()
    await buyer.getByRole('button', {name:'模拟支付'}).click()
    await buyer.getByRole('link', {name:'查看我的订阅'}).click()
    await expect(buyer.getByText('70 GiB', {exact:true})).toBeVisible()
    await buyer.getByRole('button', {name:'续费'}).click()
    const checkout = buyer.getByRole('dialog')
    await expect(checkout.getByText('¥35.99')).toBeVisible()
    await expect(checkout.getByText('延长 15 天')).toBeVisible()
    await checkout.getByRole('button', {name:'关闭'}).click()
  } finally {
    await toggle('下架')
  }
  await buyer.reload()
  await expect(buyer.getByText(/该套餐已下架/)).toBeVisible()
  await expect(buyer.getByRole('button', {name:'续费'})).toHaveCount(0)
  await expect(buyer.getByRole('button', {name:'获取订阅链接'})).toBeVisible()
  await client.close()
})
