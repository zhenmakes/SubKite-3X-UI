// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, test } from '@playwright/test'
import type { Model, Order } from '../src/api/client'
import { adminURL, userURL } from './portals'
import { goToAdminView } from './admin-nav'

test('管理员独立配置 Stripe，切换时清空表单，轮换凭证需处理原 Webhook', async ({page}) => {
  let saved: Model['StripeSettings'] = {
    revision: 1, enabled: false, hasKey: false, hasWebhookSecret: false,
    returnUrl: 'https://example.test/orders?stripe=return', webhookUrl: 'https://example.test/api/payments/stripe/webhook',
  }
  const apiKey = ['rk', 'test', 'x'.repeat(12)].join('_')
  const webhookSecret = 'whsec_' + 'y'.repeat(12)
  let posts = 0
  await page.route(adminURL + '/api/**', route => {
    const req = route.request()
    const path = new URL(req.url()).pathname
    const json = (data: unknown, status = 200) => route.fulfill({json: data, status})
    if (path === '/api/setup') return json({initialized: true})
    if (path === '/api/me') return json({id: 'staff', role: 'admin', email: 'staff@example.test'})
    if (path === '/api/site') return json({siteName: 'SubKite'})
    if (path === '/api/admin/payments/alipay') {
      expect(req.method()).toBe('GET')
      return json({revision: 1, enabled: false, appId: '', sellerId: '', hasKeys: false, notifyUrl: '', returnUrl: ''})
    }
    if (path !== '/api/admin/payments/stripe') return json([])
    if (req.method() === 'POST') {
      const body = req.postDataJSON() as Model['UpdateStripeSettings']
      expect(body.sandbox).toBe(true)
      expect(body.confirmLive).toBeUndefined()
      expect(body.revision).toBe(saved.revision)
      expect(body.reason).toBe('验收测试渠道')
      if (++posts === 1) {
        expect(body.enabled && body.apiKey === apiKey && body.webhookSecret === webhookSecret).toBe(true)
      } else if (posts === 2) {
        expect(body.apiKey === apiKey + 'x' && body.webhookSecret === '').toBe(true)
      } else {
        expect(body.apiKey === undefined && body.webhookSecret === undefined).toBe(true)
      }
      saved = {...saved, enabled: body.enabled, hasKey: true, hasWebhookSecret: posts === 1, revision: saved.revision + 1}
      if (posts === 3) return json({code: 'settings_conflict', message: '配置已更新'}, 409)
    }
    return json(saved)
  })
  await page.goto(adminURL + '/admin?view=orders')
  await goToAdminView(page, '支付渠道', true)
  const channel = (name: string) => page.getByRole('button', {name, exact: true})
  const form = page.getByRole('form', {name: 'Stripe 配置'})
  const enabled = form.getByRole('switch', {name: '启用渠道'})
  const key = form.getByLabel('测试 API 密钥')
  const secret = form.getByLabel('Webhook 签名密钥')
  const reason = form.getByLabel('操作原因')
  const save = form.getByRole('button', {name: '保存配置'})
  await channel('Stripe').press('Enter')
  await expect(form.getByLabel('Webhook 地址', {exact: true})).toHaveValue(saved.webhookUrl)
  await key.fill(apiKey)
  await channel('支付宝').click()
  await expect(page.getByRole('form', {name: '支付宝配置'})).toBeVisible()
  await channel('Stripe').click()
  await expect(key).toHaveValue('')
  await enabled.press('Space')
  await reason.fill('验收测试渠道')
  await save.click()
  await expect(form.getByText('请填写 Stripe 测试 API 密钥')).toBeVisible()
  await key.fill(apiKey.replace('test', 'live'))
  await save.click()
  await expect(form.getByText(/不接受生产密钥/)).toBeVisible()
  await expect(key).toHaveValue('')
  expect(posts).toBe(0)
  await key.fill(apiKey)
  await secret.fill(webhookSecret)
  await save.click()
  await expect(form.getByText('Stripe 配置已保存')).toBeVisible()
  await expect(key).toHaveValue('')
  await expect(secret).toHaveValue('')
  await expect(reason).toHaveValue('')
  for (const width of [320, 390, 880, 1440]) {
    await page.setViewportSize({width, height: 780})
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  }
  await key.fill(apiKey + 'x')
  await reason.fill('验收测试渠道')
  await save.click()
  await expect(form.getByText(/更换 API 密钥时/)).toBeVisible()
  await form.getByLabel('移除原 Webhook 密钥').check()
  await save.click()
  await expect(form.getByText('Stripe 配置已保存')).toBeVisible()
  await enabled.uncheck()
  await reason.fill('验收测试渠道')
  await save.click()
  await expect(save).toBeDisabled()
  await form.getByRole('button', {name: '重新载入'}).click()
  await expect(reason).toHaveValue('')
  expect(posts).toBe(3)
})

test('Stripe 按环境复用已保存的凭据，切换环境清空输入并要求重新确认收款', async ({page}) => {
  let saved: Model['StripeSettings'] = {
    revision: 2, enabled: true, sandbox: true, hasKey: true, hasWebhookSecret: false,
    alternate: {hasKey: true, hasWebhookSecret: true},
    returnUrl: 'https://example.test/orders?stripe=return', webhookUrl: 'https://example.test/api/payments/stripe/webhook',
  }
  let posts = 0
  await page.route(adminURL + '/api/**', route => {
    const req = route.request()
    const path = new URL(req.url()).pathname
    const json = (data: unknown) => route.fulfill({json: data})
    if (path === '/api/setup') return json({initialized: true})
    if (path === '/api/me') return json({id: 'staff', role: 'admin', email: 'staff@example.test'})
    if (path === '/api/site') return json({siteName: 'SubKite'})
    if (path !== '/api/admin/payments/stripe') return json([])
    if (req.method() === 'POST') {
      posts++
      expect(req.postDataJSON()).toEqual({enabled: true, sandbox: false, revision: 2, confirmLive: true, reason: '验证配置切换'})
      saved = {...saved, sandbox: false, revision: 3, hasWebhookSecret: true, alternate: {hasKey: true, hasWebhookSecret: false}}
    }
    return json(saved)
  })
  await page.goto(adminURL + '/admin?view=payments')
  await page.getByRole('button', {name: 'Stripe', exact: true}).click()
  const form = page.getByRole('form', {name: 'Stripe 配置'})
  const confirm = form.getByRole('checkbox', {name: /确认启用真实收款/})
  const mode = form.getByRole('switch', {name: '使用沙箱'})
  const save = form.getByRole('button', {name: '保存配置'})
  await form.getByLabel('测试 API 密钥').fill('discard-on-switch')
  await form.getByLabel('Webhook 签名密钥').fill('discard-on-switch')
  await mode.press('Space')
  await expect(form.getByLabel('生产 API 密钥')).toHaveValue('')
  await expect(form.getByLabel('Webhook 签名密钥')).toHaveValue('')
  await expect(form.getByText('已配置', {exact: true})).toBeVisible()
  await confirm.check()
  await mode.check()
  await expect(form.getByText('可选', {exact: true})).toBeVisible()
  await mode.uncheck()
  await expect(confirm).not.toBeChecked()
  await form.getByLabel('操作原因').fill('验证配置切换')
  await save.click()
  await expect(form.getByText('请确认启用真实收款')).toBeVisible()
  expect(posts).toBe(0)
  for (const width of [320, 390, 880, 1440]) {
    await page.setViewportSize({width, height: 780})
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  }
  await confirm.press('Space')
  await save.click()
  await expect(form.getByText('生产 · 已启用')).toBeVisible()
  await expect(mode).not.toBeChecked()
  await expect(confirm).toHaveCount(0)
  expect(posts).toBe(1)
})

test('仅跳转到 Stripe 托管收银台，回跳丢弃不可信字段，停用后仍按原单查账', async ({page}) => {
  const order: Order = {
    id: 'example-order', kind: 'purchase', planName: '测试套餐', amountMinor: '1250', currency: 'CNY',
    createdAt: '2026-01-01T00:00:00Z', payBefore: '2099-01-01T00:00:00Z', status: 'pending',
    subscriptionId: '', reviewPending: 0, reviewReturned: 0, lines: [],
  }
  const gateway = 'https://checkout.stripe.com/c/pay/example'
  const returning = userURL + '/orders?stripe=return&order=example-order&paid=true&session_id=untrusted&amount=99999'
  let attempts = 0
  let checks = 0
  let stripe = true
  let alipay = false
  await page.addInitScript(() => localStorage.setItem('subkite.theme', 'light'))
  // An absolute URL glob can normalize its hostname and miss nested paths.
  // Intercept the entire scheme, then prove navigation used our local fixture.
  await page.route(/^https:/, route => route.request().url() === gateway
    ? route.fulfill({contentType: 'text/html', body: '<p>Local Stripe fixture</p>'}) : route.abort())
  await page.route(userURL + '/api/**', route => {
    const req = route.request()
    const url = new URL(req.url())
    const json = (data: unknown, status = 200) => route.fulfill({json: data, status})
    if (url.pathname === '/api/site') return json({siteName: 'SubKite', stripeSandbox: stripe, alipaySandbox: alipay})
    if (url.pathname === '/api/me') return json({id: 'member', role: 'user', email: 'member@example.test'})
    if (url.pathname === '/api/orders') return json([order])
    if (url.pathname === '/api/orders/' + order.id) return json(order)
    if (url.pathname.endsWith('/events')) return json({items: [], nextBefore: ''})
    if (url.pathname.endsWith('/checkout')) {
      expect(req.method()).toBe('POST')
      expect(req.postData()).toBeNull()
      expect(url.search).toBe('?method=stripe')
      order.stripeAttempt = true
      return json({method: 'stripe', url: ++attempts === 1 ? 'https://checkout.stripe.com.example.test/bad' : gateway + '#test',
        expiresAt: order.payBefore})
    }
    if (url.pathname.endsWith('/check-payment')) {
      expect(req.method()).toBe('POST')
      expect(req.postData()).toBeNull()
      expect(url.pathname + url.search).toBe('/api/orders/' + order.id + '/check-payment')
      if (++checks === 1) return json({code: 'unconfirmed', message: '暂未确认 Stripe 付款'}, 409)
      order.status = 'delivered'
      return json(order)
    }
    return json({unreadCount: 0})
  })
  const dialog = page.getByRole('dialog')
  const details = page.getByRole('button', {name: '详情', exact: true})
  const pay = dialog.getByRole('button', {name: 'Stripe 测试支付'})
  const other = dialog.getByRole('button', {name: '扫码支付'})
  await page.goto('/orders')
  await details.click()
  await expect(pay).toBeVisible()
  await expect(other).toHaveCount(0)
  alipay = true
  await page.reload()
  await details.click()
  await expect(other).toBeVisible()
  await pay.click()
  await expect(dialog).toContainText('已阻止跳转')
  await expect(other).toHaveCount(0)
  await pay.click()
  await expect(page).toHaveURL(gateway + '#test')
  await expect(page.getByText('Local Stripe fixture')).toBeVisible()
  stripe = false
  await page.setViewportSize({width: 320, height: 680})
  await page.goto(returning)
  await expect(page).toHaveURL(userURL + '/orders')
  await expect(dialog).toContainText('暂未确认 Stripe 付款')
  await expect(dialog).toContainText('¥12.50')
  await expect(dialog).toContainText('待处理')
  await expect(pay).toHaveCount(0)
  await expect(other).toHaveCount(0)
  expect(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await dialog.getByRole('button', {name: '查询支付结果'}).click()
  await expect(dialog).toContainText('已交付')
  await page.goto(returning)
  await expect(dialog).toContainText('已交付')
  expect(checks).toBe(2)
  expect(attempts).toBe(2)
})

test('正式支付确认前不发请求，响应环境错配时拒绝跳转', async ({page}) => {
  const order: Order = {
    id: 'live-check', kind: 'purchase', planName: '示例套餐', amountMinor: '1250', currency: 'CNY',
    createdAt: '2026-01-01T00:00:00Z', payBefore: '2099-01-01T00:00:00Z', status: 'pending',
    subscriptionId: '', reviewPending: 0, reviewReturned: 0, lines: [],
  }
  const attempts: string[] = []
  await page.route(/^https:/, route => route.abort())
  await page.route(userURL + '/api/**', route => {
    const url = new URL(route.request().url())
    const json = (data: unknown) => route.fulfill({json: data})
    if (url.pathname === '/api/site') return json({siteName: 'SubKite', stripeLive: true, alipayLive: true})
    if (url.pathname === '/api/me') return json({id: 'member', role: 'user', email: 'member@example.test'})
    if (url.pathname === '/api/orders') return json([order])
    if (url.pathname === '/api/orders/' + order.id) return json(order)
    if (url.pathname.endsWith('/events')) return json({items: [], nextBefore: ''})
    if (url.pathname.endsWith('/checkout')) {
      attempts.push(url.search)
      return json({method: 'stripe', live: false, expiresAt: order.payBefore,
        url: 'https://checkout.stripe.com/c/pay/cs_test_example'})
    }
    return json({unreadCount: 0})
  })
  await page.setViewportSize({width: 360, height: 760})
  await page.goto('/orders')
  await page.getByRole('button', {name: '详情', exact: true}).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('button', {name: '扫码支付'}).click()
  await expect(dialog).toContainText('确认正式支付')
  await expect(dialog).toContainText('真实扣款')
  await dialog.getByRole('button', {name: '返回订单'}).click()
  await dialog.getByRole('button', {name: 'Stripe 正式支付'}).click()
  await expect(dialog).toContainText('¥12.50')
  expect(attempts).toEqual([])
  await dialog.getByRole('button', {name: '继续正式支付'}).click()
  await expect(dialog).toContainText('支付信息异常')
  expect(attempts).toEqual(['?method=stripe&live=true'])
  await expect(page).toHaveURL(userURL + '/orders')
})
