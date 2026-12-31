// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, test } from '@playwright/test'
import type { Model, Order } from '../src/api/client'
import { adminURL, userURL } from './portals'

const gatewayUrl = 'https://pay.example.test'

test('EPUSDT 仅支持正式支付，管理员明确确认，修改商户需重新填写密钥，停用后保留配置', async ({page}) => {
  let saved: Model['EpusdtSettings'] = {
    revision: 1, enabled: false, gatewayUrl: '', pid: '', hasSecret: false,
    returnUrl: 'https://example.test/orders?epusdt=return', notifyUrl: 'https://example.test/api/payments/epusdt/notify',
  }
  const secretKey = 'synthetic-example-credential'
  const reason = '验收收款设置'
  let posts = 0
  await page.route(adminURL + '/api/**', route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    const json = (data: unknown, status = 200) => route.fulfill({json: data, status})
    if (path === '/api/setup') return json({initialized: true})
    if (path === '/api/me') return json({id: 'staff', role: 'admin', email: 'staff@example.test'})
    if (path === '/api/site') return json({siteName: 'SubKite'})
    if (path !== '/api/admin/payments/epusdt') return json([])
    if (request.method() === 'POST') {
      const body = request.postDataJSON() as Model['UpdateEpusdtSettings']
      const enabled = ++posts === 1
      expect(body).toEqual({enabled, revision: saved.revision, reason, gatewayUrl, pid: 'shop-1',
        ...(enabled && {secretKey, confirmLive: true})})
      saved = {...saved, revision: saved.revision + 1, hasSecret: true, gatewayUrl, pid: 'shop-1', enabled}
      if (posts === 2) return json({code: 'settings_conflict', message: '配置已更新'}, 409)
    }
    return json(saved)
  })
  await page.goto(adminURL + '/admin?view=payments')
  const tab = (name: string) => page.getByRole('button', {name, exact: true})
  const form = page.getByRole('form', {name: 'EPUSDT 配置'})
  const enabled = form.getByRole('switch', {name: '启用渠道'})
  const confirm = form.getByRole('checkbox', {name: /确认启用真实收款/})
  const key = form.getByLabel('商户密钥', {exact: true})
  const pid = form.getByLabel('商户编号 PID')
  const save = form.getByRole('button', {name: '保存配置'})
  await tab('EPUSDT').press('Enter')
  await expect(form.getByRole('switch', {name: '使用沙箱'})).toHaveCount(0)
  await expect(form.getByText('生产 · 已停用')).toBeVisible()
  await expect(form.getByLabel('异步通知地址')).toHaveValue(saved.notifyUrl)
  await expect(form.getByLabel('支付返回地址')).toHaveValue(saved.returnUrl)
  await expect(key).toHaveAttribute('type', 'password')
  await key.fill(secretKey)
  await tab('支付宝').click()
  await tab('EPUSDT').click()
  await expect(key).toHaveValue('')
  await enabled.press('Space')
  await form.getByLabel('网关地址').fill(gatewayUrl)
  await pid.fill('shop-1')
  await form.getByLabel('操作原因').fill(reason)
  await save.click()
  await expect(form.getByText('请确认启用真实收款')).toBeVisible()
  await expect(form.getByText('请填写商户密钥')).toBeVisible()
  expect(posts).toBe(0)
  await key.fill(secretKey)
  await confirm.press('Space')
  await save.click()
  await expect(form.getByText('EPUSDT 配置已保存')).toBeVisible()
  await expect(form.getByText('生产 · 已启用')).toBeVisible()
  await expect(key).toHaveValue('')
  await expect(confirm).toHaveCount(0)
  for (const width of [320, 390, 880, 1440]) {
    await page.setViewportSize({width, height: 780})
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  }
  await pid.fill('shop-2')
  await form.getByLabel('操作原因').fill(reason)
  await confirm.check()
  await save.click()
  await expect(form.getByText(/更换网关或商户编号时，请重新填写/)).toBeVisible()
  expect(posts).toBe(1)
  await pid.fill('shop-1')
  await enabled.uncheck()
  await save.click()
  await expect(save).toBeDisabled()
  await form.getByRole('button', {name: '重新载入'}).click()
  await expect(form.getByText('生产 · 已停用')).toBeVisible()
  await expect(form.getByLabel('操作原因')).toHaveValue('')
  expect(posts).toBe(2)
})

test('EPUSDT 需确认后再跳转至指定收银台，回跳只看服务端状态，停用后仍可刷新订单', async ({page}) => {
  const order: Order = {
    id: 'example-order', kind: 'purchase', planName: '测试套餐', amountMinor: '1250', currency: 'CNY',
    createdAt: '2026-01-01T00:00:00Z', payBefore: '2099-01-01T00:00:00Z', status: 'pending',
    subscriptionId: '', reviewPending: 0, reviewReturned: 0, lines: [],
  }
  const gateway = gatewayUrl + '/pay/checkout-counter/fixture'
  let enabled = true
  let attempts = 0
  let checks = 0
  await page.addInitScript(() => localStorage.setItem('subkite.theme', 'light'))
  await page.route(/^https:/, route => route.request().url() === gateway
    ? route.fulfill({contentType: 'text/html', body: '<p>Local EPUSDT fixture</p>'}) : route.abort())
  await page.route(userURL + '/api/**', route => {
    const request = route.request()
    const url = new URL(request.url())
    const json = (data: unknown, status = 200) => route.fulfill({json: data, status})
    if (url.pathname === '/api/site') return json({siteName: 'SubKite', alipaySandbox: true, stripeLive: true,
      ...(enabled && {epusdtLive: true, epusdtOrigin: gatewayUrl})})
    if (url.pathname === '/api/me') return json({id: 'member', role: 'user', email: 'member@example.test'})
    if (url.pathname === '/api/orders') return json([order])
    if (url.pathname === '/api/orders/' + order.id) return json(order)
    if (url.pathname.endsWith('/events')) return json({nextBefore: '', items: !order.epusdtAttempt ? [] :
      [{kind: 'payment.epusdt_checkout', createdAt: order.createdAt}]})
    if (url.pathname.endsWith('/checkout')) {
      expect(request.method()).toBe('POST')
      expect(request.postData()).toBeNull()
      expect(url.search).toBe('?method=epusdt&live=true')
      order.epusdtAttempt = order.paymentLive = true
      return json({method: 'epusdt', live: true, expiresAt: order.payBefore,
        url: ++attempts === 1 ? gateway.replace('.test/', '.test.invalid/') : gateway})
    }
    if (url.pathname.endsWith('/check-payment')) {
      expect(request.method()).toBe('POST')
      expect(request.postData()).toBeNull()
      expect(url.pathname + url.search).toBe('/api/orders/' + order.id + '/check-payment')
      if (++checks === 1) return json({code: 'unconfirmed', message: '支付结果待确认，请勿重复付款'}, 409)
      order.status = 'delivered'
      return json(order)
    }
    return json({unreadCount: 0})
  })
  await page.setViewportSize({width: 320, height: 720})
  await page.goto('/orders')
  await page.getByRole('button', {name: '详情', exact: true}).click()
  const dialog = page.getByRole('dialog')
  const pay = dialog.getByRole('button', {name: /EPUSDT/})
  const confirm = dialog.getByRole('button', {name: '继续正式支付'})
  const others = dialog.getByRole('button', {name: /扫码支付|Stripe/})
  await expect(others).toHaveCount(2)
  expect(await pay.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await pay.press('Enter')
  await expect(dialog).toContainText('确认正式支付')
  await expect(dialog).toContainText('TRC20')
  await expect(dialog).toContainText('无法撤销')
  await expect(dialog).toContainText('¥12.50')
  expect(attempts).toBe(0)
  await confirm.click()
  await expect(dialog).toContainText('已阻止跳转')
  await expect(others).toHaveCount(0)
  await expect(dialog).toContainText('已发起 EPUSDT 正式支付')
  await pay.click()
  await confirm.click()
  await expect(page).toHaveURL(gateway)
  await expect(page.getByText('Local EPUSDT fixture')).toBeVisible()
  enabled = false
  await page.goto(userURL + '/orders?epusdt=return&order=example-order&status=2&amount=999&trade_id=fake')
  await expect(page).toHaveURL(userURL + '/orders')
  await expect(dialog).toContainText('支付结果待确认，请勿重复付款')
  await expect(dialog).toContainText('¥12.50')
  await expect(dialog).toContainText('待处理')
  await expect(others).toHaveCount(0)
  await expect(pay).toHaveCount(0)
  expect(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await dialog.getByRole('button', {name: '刷新支付状态'}).click()
  await expect(dialog).toContainText('已交付')
  expect(checks).toBe(2)
  expect(attempts).toBe(2)
})
