// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, test, type Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import { adminURL } from './portals'
import { goToAdminView } from './admin-nav'
import type { AdminSettings, Model, Plan } from '../src/api/client'

const site = {siteName: 'SubKite', logoUrl: '', registrationEnabled: true, orderingPaused: false,
  verifyRegistration: true, passwordRecovery: true}
const plan: Plan = {id: 'monthly', name: '测试月度套餐', currency: 'CNY', revision: '1', priceMinor: '1500',
  days: 0, quotaBytes: '10737418240', topupMinor: '500', topupBytes: '1073741824', lines: ['样例'],
  periods: [{months: 1, priceMinor: '1500'}, {months: 3, priceMinor: '3900'}]}
const email = 'member@example.test'

async function layout(page: Page) {
  for (const width of [320, 390, 860, 1440]) {
    await page.setViewportSize({width, height: 830})
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth &&
      [...document.querySelectorAll('[role=dialog]')].every(el => el.scrollWidth <= el.clientWidth)),
    '页面宽度 ' + width).toBe(true)
  }
}

for (const purpose of ['register', 'reset'] as const) {
  test('订阅中心邮箱验证并继续确认季付订单 · ' + purpose, async ({page}) => {
    let authenticated = false, resets = 0, codes = 0
    const password = randomUUID()
    const user = {id: 'me', email, role: 'user'}
    if (purpose === 'register') await page.addInitScript(() => localStorage.setItem('subkite.theme', 'light'))
    await page.route(url => url.pathname.startsWith('/api/'), route => {
      const request = route.request()
      const path = new URL(request.url()).pathname
      if (path === '/api/site') return route.fulfill({json: site})
      if (path === '/api/me') return route.fulfill(authenticated ? {json: user} : {status: 401, json: {}})
      if (path === '/api/plans') return route.fulfill({json: [plan]})
      if (path === '/api/auth/email-code') {
        expect(request.postDataJSON()).toEqual({email, purpose})
        codes++
        return route.fulfill({json: {message: 'ok'}})
      }
      if (path === '/api/auth/reset-password') {
        expect(request.postDataJSON()).toEqual({email, code: '012345', password})
        resets++
        return route.fulfill({json: {message: 'ok'}})
      }
      if (path === '/api/auth/login' || path === '/api/auth/register') {
        expect(request.postDataJSON()).toEqual(purpose === 'reset' ? {email, password} : {email, code: '012345', password})
        authenticated = true
        return route.fulfill({json: user})
      }
      return route.fulfill({json: []})
    })
    await page.goto('/')
    await page.getByText('季付', {exact: true}).click()
    await page.getByRole('button', {name: '立即订阅'}).click()
    const modal = page.getByRole('dialog')
    const button = (name: string) => modal.getByRole('button', {name, exact: true})
    if (purpose === 'register') {
      await button('立即注册').click()
      await button('发送验证码').press('Enter')
      await expect(modal.getByText('请输入有效的邮箱地址')).toBeVisible()
      await modal.getByLabel('邮箱地址').fill(email)
    } else {
      await modal.getByLabel('邮箱地址').fill(email)
      await button('忘记密码？').press('Enter')
      await expect(modal.getByLabel('邮箱地址')).toHaveValue(email)
    }
    await button('发送验证码').click()
    await expect(modal.getByRole('button', {name: /秒后重发/})).toBeDisabled()
    await layout(page)
    await modal.getByLabel('邮箱验证码').fill('012345')
    if (purpose === 'register') {
      await modal.getByPlaceholder('至少 8 个字符').fill(password)
      await button('注册并登录').click()
    } else {
      await modal.getByLabel('新密码', {exact: true}).fill(password)
      await modal.getByLabel('确认新密码').fill(password)
      await button('重置密码').click()
      await expect(modal.getByText('密码已重置，请使用新密码登录。')).toBeVisible()
      await expect(modal.getByLabel('邮箱地址')).toHaveValue(email)
      await expect(modal.getByPlaceholder('请输入密码')).toHaveValue('')
      await modal.getByPlaceholder('请输入密码').fill(password)
      await button('登录').click()
      expect(resets).toBe(1)
    }
    await expect(modal.getByRole('heading', {name: '确认订单'})).toBeVisible()
    await expect(modal.getByRole('radio', {name: '季付'})).toBeChecked()
    expect(codes).toBe(1)
  })
}

test('设置邮箱验证、向当前管理员发测试邮件、查看自动重试并编辑模板', async ({page}) => {
  let settings: AdminSettings = {...site, revision: 1, verifyRegistration: false, passwordRecovery: false,
    smtp: {enabled: true, username: '', hasPassword: false, host: 'mail.example.test', port: 587,
      fromAddress: 'sender@example.test', tlsMode: 'starttls'}}
  let template: Model['MailTemplate'] = {kind: 'register', subject: '旧主题', body: '{{code}}',
    defaultSubject: '{{site}} 注册', defaultBody: '验证码 {{code}}', revision: 1}
  let sent = false, reads = 0
  const user = {id: 'admin', email: 'operator@example.test', role: 'admin'}
  await page.route(url => url.pathname.startsWith('/api/'), route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path === '/api/site') return route.fulfill({json: site})
    if (path === '/api/me') return route.fulfill({json: user})
    if (path === '/api/setup') return route.fulfill({json: {initialized: true, database: 'sqlite'}})
    if (path === '/api/admin/overview') return route.fulfill({json: {
      database: 'sqlite', users: 0, disabledUsers: 0, orders: 0, paidOrders: 0, revenueMinor: '0',
      activeSubscriptions: 0, attentionOrders: 0, activePlans: 1,
    }})
    if (path === '/api/admin/settings') {
      if (request.method() === 'POST') {
        expect(request.postDataJSON()).toMatchObject({verifyRegistration: true, passwordRecovery: true, revision: 1})
        settings = {...settings, verifyRegistration: true, passwordRecovery: true, revision: 2}
      }
      return route.fulfill({json: settings})
    }
    if (path === '/api/admin/mail') {
      const pending = sent && ++reads === 1
      const now = new Date().toISOString()
      const overview: Model['MailOverview'] = {templates: [template,
        {...template, kind: 'verify'},
        {...template, kind: 'expiry', subject: '{{site}} 到期提醒', body: '{{detail}}', defaultBody: '{{detail}}'},
      ], deliveries: sent ? [{
        id: '1', kind: 'test', recipient: 'o***@example.test', createdAt: now, updatedAt: now,
        status: pending ? 'pending' : 'sent', attempts: pending ? 1 : 2, errorCode: pending ? 'smtp_network' : '',
      }] : []}
      return route.fulfill({json: overview})
    }
    if (path === '/api/admin/mail/test') {
      expect(request.postDataJSON()).toEqual({revision: 2})
      sent = true
      return route.fulfill({json: {message: 'ok'}})
    }
    if (path === '/api/admin/mail/template') {
      const body = request.postDataJSON()
      expect(body).toEqual({subject: template.defaultSubject, body: template.defaultBody, kind: 'register', revision: 1, reason: '还原模板'})
      template = {...template, subject: body.subject, body: body.body, revision: 2}
      return route.fulfill({json: template})
    }
    return route.fulfill({json: []})
  })
  await page.goto(adminURL + '/admin')
  await goToAdminView(page, '系统设置')
  const button = (name: string) => page.getByRole('button', {name, exact: true})
  await page.getByRole('switch', {name: '注册邮箱验证码'}).check()
  await page.getByRole('switch', {name: '邮箱找回密码'}).check()
  await expect(button('发送测试邮件')).toBeDisabled()
  await page.getByLabel('操作原因', {exact: true}).fill('开启验证码')
  await button('保存设置').click()
  await button('发送测试邮件').click()
  await expect(page.getByText('等待重试')).toBeVisible()
  await expect(page.getByText('已发送', {exact: true})).toBeVisible()
  await expect(page.getByText('o***@example.test')).toBeVisible()
  await layout(page)
  await button('编辑注册验证码模板').press('Enter')
  await page.getByLabel('邮件正文').fill('缺少占位符')
  await page.getByLabel('修改原因').fill('还原模板')
  await button('保存模板').click()
  await expect(page.getByText('请在正文中保留 {{code}}')).toBeVisible()
  await button('恢复默认').click()
  await layout(page)
  await button('保存模板').click()
  await expect(page.getByText('注册验证码模板已保存')).toBeVisible()
  await expect(button('编辑注册验证码模板')).toContainText(template.defaultSubject)
  await button('编辑邮箱验证模板').click()
  await expect(page.getByRole('dialog')).toContainText('正文须包含 {{code}}')
  await page.keyboard.press('Escape')
  await button('编辑订阅到期模板').click()
  await expect(page.getByRole('dialog')).toContainText('正文须包含 {{detail}}')
  await page.getByLabel('邮件正文').fill('缺少详细内容')
  await page.getByLabel('修改原因').fill('调整提醒')
  await button('保存模板').click()
  await expect(page.getByText('请在正文中保留 {{detail}}')).toBeVisible()
})
