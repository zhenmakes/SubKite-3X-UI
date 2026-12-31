// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, test } from '@playwright/test'
import type { Model, Order, Plan } from '../src/api/client'
import { adminURL, userURL } from './portals'
import { goToAdminView } from './admin-nav'

test('管理员可配置和停用沙箱，保存后清空密钥，版本冲突时重新载入', async ({page}) => {
  const privateSample = 'ZXhh\nbXBsZS0x'
  const publicSample = 'ZXhhbXBs\nZS0y'
  let saved: Model['AlipaySettings'] = {
    enabled: false, hasKeys: false, revision: 1, appId: '', sellerId: '',
    notifyUrl: 'https://example.test/api/payments/alipay/notify', returnUrl: 'https://example.test/orders?alipay=return',
  }
  let posts = 0
  await page.route(adminURL + '/api/**', route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    const json = (data: unknown, status = 200) => route.fulfill({json: data, status})
    if (path === '/api/setup') return json({initialized: true})
    if (path === '/api/me') return json({id: 'admin', role: 'admin', email: 'operator@example.test'})
    if (path === '/api/site') return json({siteName: 'SubKite'})
    if (path !== '/api/admin/payments/alipay') return json([])
    if (request.method() === 'POST') {
      const body = request.postDataJSON() as Model['UpdateAlipaySettings']
      expect(body.sandbox).toBe(true)
      expect(body.confirmLive).toBeUndefined()
      expect(body.revision).toBe(saved.revision)
      expect(body.reason).toBe('验收沙箱配置')
      if (++posts === 1) {
        expect(body.privateKey).toBe(privateSample.replace('\n', ''))
        expect(body.alipayPublicKey).toBe(publicSample.replace('\n', ''))
      } else {
        expect(body).not.toHaveProperty('privateKey')
        expect(body).not.toHaveProperty('alipayPublicKey')
      }
      saved = {...saved, enabled: body.enabled, hasKeys: true, revision: saved.revision + 1,
        appId: body.appId, sellerId: body.sellerId}
      if (posts === 3) return json({code: 'settings_conflict', message: '配置已更新'}, 409)
    }
    return json(saved)
  })
  await page.goto(adminURL + '/admin?view=orders')
  await goToAdminView(page, '支付渠道', true)
  const input = (name: string) => page.getByLabel(name, {exact: true})
  const save = page.getByRole('button', {name: '保存配置'})
  await expect(page.getByText(/请勿上传生产密钥/)).toBeVisible()
  await expect(input('使用沙箱')).toBeChecked()
  await expect(input('启用渠道')).not.toBeChecked()
  await expect(input('异步通知地址')).toHaveValue(saved.notifyUrl)
  await expect(input('支付返回地址')).toHaveValue(saved.returnUrl)
  await input('启用渠道').press('Space')
  await input('APP ID').fill('123')
  await input('卖家 UID').fill('456')
  const privateKey = input('应用私钥')
  const publicKey = input('支付宝公钥')
  const toggle = (name: string) => page.getByRole('button', {name, exact: true})
  for (const key of [privateKey, publicKey]) {
    await expect(key).toHaveJSProperty('tagName', 'TEXTAREA')
    await expect(key).toHaveCSS('resize', 'vertical')
    await key.scrollIntoViewIfNeeded()
    const {x, y, width, height} = (await key.boundingBox())!
    await page.mouse.move(x + width - 5, y + height - 5)
    await page.mouse.down()
    await page.mouse.move(x + width + 24, y + height + 40, {steps: 5})
    await page.mouse.up()
    await expect.poll(async () => (await key.boundingBox())!.height).toBeGreaterThan(height)
    expect((await key.boundingBox())!.width).toBe(width)
  }
  await privateKey.fill(privateSample)
  await input('操作原因').fill('验收沙箱配置')
  await save.click()
  await expect(page.getByText('请填写支付宝公钥')).toBeVisible()
  expect(posts).toBe(0)
  await publicKey.fill(publicSample)
  for (const key of [privateKey, publicKey]) await expect(key).toHaveCSS('-webkit-text-security', 'disc')
  await toggle('显示应用私钥').press('Enter')
  await expect(privateKey).toHaveCSS('-webkit-text-security', 'none')
  await expect(publicKey).toHaveCSS('-webkit-text-security', 'disc')
  await toggle('显示支付宝公钥').click()
  await toggle('隐藏应用私钥').press('Space')
  await expect(privateKey).toHaveCSS('-webkit-text-security', 'disc')
  await expect(publicKey).toHaveCSS('-webkit-text-security', 'none')
  await expect(privateKey).toHaveValue(privateSample)
  await expect(publicKey).toHaveValue(publicSample)
  await save.click()
  await expect(page.getByText('支付配置已保存')).toBeVisible()
  await expect(input('应用私钥')).toHaveValue('')
  await expect(input('支付宝公钥')).toHaveValue('')
  await expect(input('操作原因')).toHaveValue('')
  await expect(toggle('显示支付宝公钥')).toBeVisible()
  await input('应用私钥').fill('unsaved-sandbox-key')
  await toggle('显示应用私钥').click()
  await input('操作原因').fill('未保存的内容')
  await input('使用沙箱').press('Space')
  await expect(input('启用渠道')).toBeChecked()
  await expect(page.getByText(/启用后将真实收款/)).toBeVisible()
  await expect(input('应用私钥')).toHaveValue('')
  await expect(toggle('显示应用私钥')).toBeVisible()
  await expect(input('操作原因')).toHaveValue('')
  await expect(input('APP ID')).toHaveValue('')
  await expect(input('卖家 UID')).toHaveValue('')
  await input('APP ID').fill('111')
  await input('卖家 UID').fill('222')
  await input('应用私钥').fill('new-private')
  await input('支付宝公钥').fill('new-public')
  await input('操作原因').fill('验证生产配置')
  await save.click()
  await expect(page.getByText('请确认启用真实收款')).toBeVisible()
  expect(posts).toBe(1)
  await input('使用沙箱').check()
  await expect(input('APP ID')).toHaveValue('123')
  await expect(input('卖家 UID')).toHaveValue('456')
  await expect(input('支付宝公钥')).toHaveValue('')
  await expect(input('应用私钥')).toHaveValue('')
  await expect(save).toBeDisabled()
  for (const width of [320, 390, 881, 1440]) {
    await page.setViewportSize({width, height: 800})
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  }
  await input('启用渠道').uncheck()
  await input('操作原因').fill('验收沙箱配置')
  await save.click()
  await expect(page.getByText('支付配置已保存')).toBeVisible()
  await expect(input('启用渠道')).not.toBeChecked()
  await input('启用渠道').check()
  await input('操作原因').fill('验收沙箱配置')
  await save.click()
  await expect(save).toBeDisabled()
  await page.getByRole('button', {name: '重新载入'}).click()
  await expect(input('操作原因')).toHaveValue('')
  expect(posts).toBe(3)
})

test('沙箱收银台跳转后仅按服务端状态展示，停用后可查单，已入账不再发起支付', async ({page}) => {
  const plan: Plan = {
    id: 'sample', name: '测试套餐', revision: '1', currency: 'CNY', priceMinor: '1250', days: 30, lines: ['演示线路'],
    quotaBytes: '1073741824', topupBytes: '1073741824', topupMinor: '100',
  }
  const order: Order = {
    id: 'test-order', kind: 'purchase', planName: plan.name, amountMinor: plan.priceMinor, currency: plan.currency,
    createdAt: '2026-01-01T00:00:00Z', payBefore: '2099-01-01T00:00:00Z', status: 'pending',
    subscriptionId: '', reviewPending: 0, reviewReturned: 0, lines: [],
  }
  const gateway = 'https://openapi-sandbox.dl.alipaydev.com/gateway.do?example=test'
  const returning = '/orders?alipay=return&order=' + order.id + '&trade_status=TRADE_SUCCESS&total_amount=999999'
  let checks = 0
  await page.addInitScript(() => localStorage.setItem('subkite.theme', 'light'))
  await page.route(/^https:/, route => route.request().url() === gateway
      ? route.fulfill({contentType: 'text/html', body: '<p>Local Alipay fixture</p>'}) : route.abort())
  await page.route(userURL + '/api/**', route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    const json = (data: unknown, status = 200) => route.fulfill({json: data, status})
    if (path === '/api/site') return json({siteName: 'SubKite', alipaySandbox: !order.alipayAttempt})
    if (path === '/api/me') return json({id: 'member', role: 'user', email: 'buyer@example.test'})
    if (path === '/api/plans') return json([plan])
    if (path === '/api/orders') return json(request.method() === 'POST' ? order : [order])
    if (path === '/api/orders/' + order.id) return json(order)
    if (path.endsWith('/events')) return json({items: [], nextBefore: ''})
    if (path.endsWith('/checkout')) {
      expect(request.method()).toBe('POST')
      expect(new URL(request.url()).searchParams.get('method')).toBe('desktop')
      order.alipayAttempt = true
      return json({method: 'desktop', url: gateway})
    }
    if (path.endsWith('/check-payment')) {
      expect(request.method()).toBe('POST')
      expect(request.postData()).toBeNull()
      if (++checks === 1) return json({code: 'pending', message: '沙箱暂未确认付款'}, 409)
      order.status = 'delivered'
      return json(order)
    }
    return json({unreadCount: 0})
  })
  const dialog = page.getByRole('dialog')
  const button = (name: string) => page.getByRole('button', {name, exact: true})
  await page.goto('/')
  await expect(page.getByText(/支持支付宝沙箱测试/)).toBeVisible()
  await button('立即订阅').click()
  await expect(dialog).toContainText('不涉及真实扣款')
  await button('提交订单').click()
  await button('电脑网站支付').click()
  await expect(page).toHaveURL(gateway)
  await expect(page.getByText('Local Alipay fixture')).toBeVisible()
  await page.setViewportSize({width: 320, height: 680})
  await page.goto(userURL + returning)
  await expect(page).toHaveURL(userURL + '/orders')
  await expect(dialog).toContainText('沙箱暂未确认付款')
  await expect(dialog).toContainText('¥12.50')
  await expect(dialog).toContainText('待处理')
  await expect(dialog.getByRole('button', {name: /网站支付|扫码支付/})).toHaveCount(0)
  expect(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  expect(checks).toBe(1)
  await button('查询支付结果').click()
  await expect(dialog).toContainText('已交付')
  await expect(button('查询支付结果')).toHaveCount(0)
  await page.goto(returning)
  await expect(dialog).toContainText('已交付')
  expect(checks).toBe(2)
  for (const status of ['cancelled', 'expired']) {
    order.status = status
    await page.goto('/orders')
    await button('详情').click()
    await expect(button('查询支付结果')).toBeVisible()
    await expect(dialog).toContainText('两次查单请间隔至少 5 秒')
    await expect(dialog.getByRole('button', {name: /网站支付|扫码支付/})).toHaveCount(0)
  }
})

for (const mode of ['wap', 'qr'] as const) {
  test(mode === 'wap' ? '关闭二维码后可切换手机网站支付，过期码不可继续展示' : '扫码支付仅在本地展示，手动查单后可自动确认到账', async ({page}) => {
    const order: Order = {
      id: 'scan-order', kind: 'purchase', planName: '测试套餐', amountMinor: '1250', currency: 'CNY',
      createdAt: '2026-01-01T00:00:00Z', payBefore: '2099-01-01T00:00:00Z', status: 'pending',
      subscriptionId: '', reviewPending: 0, reviewReturned: 0, lines: [],
    }
    const gateway = 'https://openapi-sandbox.dl.alipaydev.com/gateway.do?example=wap'
    const payload = 'https://example.test/qr/private-checkout'
    const choices: string[] = []
    let checks = 0
    let leaked = false
    page.on('request', req => { if (req.url().includes('example.test/qr')) leaked = true })
    await page.route(/^https:/, route => route.request().url() === gateway
      ? route.fulfill({contentType: 'text/html', body: '<p>Local Alipay fixture</p>'}) : route.abort())
    await page.route(userURL + '/api/**', route => {
      const request = route.request()
      const url = new URL(request.url())
      const path = url.pathname
      const json = (data: unknown, status = 200) => route.fulfill({json: data, status})
      if (path === '/api/site') return json({siteName: 'SubKite', alipaySandbox: true})
      if (path === '/api/me') return json({id: 'member', role: 'user', email: 'buyer@example.test'})
      if (path === '/api/orders') return json([order])
      if (path === '/api/orders/' + order.id) return json(order)
      if (path.endsWith('/events')) return json({items: [], nextBefore: ''})
      if (path.endsWith('/checkout')) {
        expect(request.method()).toBe('POST')
        const method = url.searchParams.get('method')
        choices.push(method || '')
        order.alipayAttempt = true
        if (method === 'wap') return json({method, url: gateway})
        expect(method).toBe('qr')
        return json({method, qrCode: payload, expiresAt: new Date(Date.now() + 120_000).toISOString()})
      }
      if (path.endsWith('/check-payment')) {
        expect(request.method()).toBe('POST')
        if (++checks === 1) return json({code: 'unconfirmed', message: '尚未确认付款'}, 409)
        order.status = 'delivered'
        return json(order)
      }
      return json({unreadCount: 0})
    })
    const mobile = mode === 'wap'
    if (mobile) await page.clock.install()
    await page.addInitScript(theme => localStorage.setItem('subkite.theme', theme), mobile ? 'light' : 'dark')
    await page.setViewportSize(mobile ? {width: 320, height: 720} : {width: 1280, height: 900})
    await page.goto('/orders')
    await page.getByRole('button', {name: '详情', exact: true}).click()
    const dialog = page.getByRole('dialog')
    const button = (name: string) => dialog.getByRole('button', {name, exact: true})
    const code = dialog.getByRole('img', {name: '支付宝沙箱支付二维码'})
    await expect(button('电脑网站支付')).toBeVisible()
    await expect(button('手机网站支付')).toBeVisible()
    expect(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
    await button('扫码支付').press('Enter')
    await expect(code).toBeVisible()
    await expect(dialog).toContainText('¥12.50')
    expect(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
    expect(await dialog.innerHTML()).not.toContain(payload)
    expect(await page.evaluate(() => JSON.stringify([localStorage, sessionStorage]))).not.toContain(payload)
    expect(leaked).toBe(false)
    if (mobile) {
      await button('关闭二维码').click()
      await expect(code).toHaveCount(0)
      await button('扫码支付').click()
      await expect(code).toBeVisible()
      await page.clock.fastForward(121_000)
      await expect(dialog).toContainText('二维码已过期')
      await expect(code).toHaveCount(0)
      await button('手机网站支付').click()
      await expect(page).toHaveURL(gateway)
      await expect(page.getByText('Local Alipay fixture')).toBeVisible()
      expect(choices).toEqual(['qr', 'qr', 'wap'])
      expect(checks).toBe(0)
    } else {
      await button('查询支付结果').click()
      await expect(dialog).toContainText('尚未确认付款')
      await expect(button('查询支付结果')).toBeDisabled()
      await expect(dialog).toContainText('已交付')
      await expect(code).toHaveCount(0)
      await expect(button('扫码支付')).toHaveCount(0)
      expect(choices).toEqual(['qr'])
      expect(checks).toBe(2)
    }
  })
}
