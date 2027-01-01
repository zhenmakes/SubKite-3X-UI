// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { randomUUID } from 'node:crypto'
import { expect } from '@playwright/test'
import type { Model, Order, Subscription } from '../src/api/client'
import { expectApi } from './api-check'
import { grantLocal, test } from './grant'
import { adminURL } from './portals'

test('管理员对本地赠送订单补偿时长，用户可见生效记录和新到期时间，不能读取内部原因', async ({page, browser, grantAdmin}) => {
  const headers = {'X-Requested-With': 'XMLHttpRequest'}
  await expectApi('注册用户', page.request.post('/api/auth/register', {
    headers, data: {email: randomUUID() + '@example.test', password: randomUUID()},
  }))
  const {id} = await expectApi<Order>('创建订单', page.request.post('/api/orders', {
    headers, data: {kind: 'purchase', planId: 'duo', requestId: randomUUID()},
  }))
  const {subscriptionId} = await grantLocal(grantAdmin, id)
  const expiry = async () => {
    const response = await page.request.get('/api/subscriptions')
    expect(response.ok()).toBe(true)
    const subs: Subscription[] = await response.json()
    const sub = subs.find(item => item.id === subscriptionId)
    return sub?.status === 'active' && sub.expiresAt ? Date.parse(sub.expiresAt) : 0
  }
  await expect.poll(expiry).toBeGreaterThan(0)
  const before = await expiry()
  const reason = '内部补偿验收-' + randomUUID()
  const context = await browser.newContext({baseURL: adminURL, storageState: await grantAdmin.storageState()})
  try {
    const admin = await context.newPage()
    await admin.goto('/admin?view=orders')
    await admin.getByRole('searchbox').fill(id)
    const row = admin.getByRole('row').filter({hasText: id})
    await expect(row).toContainText('管理员赠送')
    await row.getByRole('button', {name: '查看进度'}).click()
    const dialog = admin.getByRole('dialog')
    await dialog.getByRole('button', {name: /订单售后/}).click()
    await expect(dialog.getByRole('button', {name: '申请全额退款'})).toHaveCount(0)
    await dialog.getByRole('button', {name: '发放补偿'}).click()
    await dialog.getByLabel('补偿天数').fill('2')
    await dialog.getByLabel('操作原因').fill(reason)
    await dialog.getByRole('button', {name: '确认发放补偿'}).click()
    const records = dialog.getByRole('region', {name: '补偿记录'})
    await expect(records).toContainText(reason)
    await expect(records).toContainText('已生效', {timeout: 20_000})
  } finally {
    await context.close()
  }

  await page.goto('/orders')
  await page.getByRole('button', {name: '详情'}).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('订单补偿已生效')
  await expect(dialog).not.toContainText(reason)
  const response = page.waitForResponse(r => new URL(r.url()).pathname === '/api/orders/' + id + '/after-sales')
  await dialog.getByRole('button', {name: /订单售后/}).click()
  const data: Model['AfterSales'] = await (await response).json()
  expect(data.canCompensate).toBe(false)
  expect(data.compensations).toHaveLength(1)
  expect(data.compensations[0]).not.toHaveProperty('reason')
  const records = dialog.getByRole('region', {name: '补偿记录'})
  await expect(records).toContainText('延长 2 天')
  await expect(records).toContainText('已生效')
  await expect(dialog).not.toContainText(reason)
  await expect(dialog.getByRole('button', {name: '发放补偿'})).toHaveCount(0)
  expect(await expiry()).toBe(before + 2 * 86_400_000)
})
