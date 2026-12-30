// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, test as base, type APIRequestContext, type Page } from '@playwright/test'
import type { Order } from '../src/api/client'
import { expectApi } from './api-check'
import { adminURL, userURL } from './portals'

const headers = {'X-Requested-With': 'XMLHttpRequest'}

// Keep the dedicated operator session isolated from every customer browser.
// Share it only for setup calls so the suite stays within the sign-in limit.
export const test = base.extend<object, {grantAdmin: APIRequestContext}>({
  grantAdmin: [async ({playwright}, use) => {
    const email = process.env.SUBKITE_TEST_ADMIN_EMAIL
    const password = process.env.SUBKITE_TEST_ADMIN_PASSWORD
    base.skip(!email || !password, '隔离测试管理员未配置')
    const admin = await playwright.request.newContext({baseURL: adminURL})
    try {
      await expectApi('登录管理员', admin.post('/api/auth/login', {headers, data: {email, password}}))
      await use(admin)
    } finally {
      await admin.dispose()
    }
  }, {scope: 'worker'}],
})

export async function grantLocal(admin: APIRequestContext, id: string) {
  const order = await expectApi<Order>('赠送权益', admin.post(adminURL + '/api/admin/orders/' + id + '/grant', {
    headers, data: {reason: '隔离环境验收', xuiDelivery: false},
  }))
  expect(order.id).toBe(id)
  expect(order.gifted).toBe(true)
  expect(order.xuiDelivery).toBeFalsy()
  expect(order.subscriptionId).toBeTruthy()
  return order
}

export async function submitAndGrant(buyer: Page, admin: APIRequestContext) {
  const dialog = buyer.getByRole('dialog')
  await expect(dialog).toContainText('暂未开放在线支付')
  const created = buyer.waitForResponse(r => r.url() === userURL + '/api/orders' && r.request().method() === 'POST')
  await dialog.getByRole('button', {name: '提交订单'}).click()
  const response = await created
  expect(response.ok()).toBe(true)
  const order: Order = await response.json()
  expect(order.status).toBe('pending')
  await expect(dialog).toContainText(order.id)
  await expect(dialog).toContainText('暂未开放在线支付')
  await expect(dialog.getByRole('button', {name: /支付|赠送/})).toHaveCount(0)
  await grantLocal(admin, order.id)
  await expect(dialog.getByRole('link', {name: '查看我的订阅'})).toBeVisible()
  await expect(dialog).toContainText('管理员赠送')
}
