// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, test, type Page } from '@playwright/test'
import type { Model } from '../src/api/client'

const inbox = {inbox: true, email: false}
const defaults = {revision: 1, expiry: inbox, usage: inbox, payment: inbox, ticket: inbox, delivery: inbox}
const email = 'm'.repeat(60) + '@example.test'

async function mockInbox(page: Page, role: string, preferences: Model['NotificationPreferences']) {
  const saves: Model['NotificationPreferencesInput'][] = []
  let codes = 0
  await page.route('/api/**', route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path === '/api/site') return route.fulfill({json: {siteName: 'SubKite', registrationEnabled: true}})
    if (path === '/api/me') return route.fulfill({json: {id: 'member', role, email}})
    if (path === '/api/notifications/unread') return route.fulfill({json: {unreadCount: 1}})
    if (path === '/api/notifications') {
      return route.fulfill({json: {unreadCount: 1, items: [{id: '1', resourceId: 'demo', label: '月度订阅',
        kind: 'subscription.expiry_3', read: false, createdAt: '2026-09-30T12:34:56Z'}]}})
    }
    if (path === '/api/notifications/preferences') {
      if (request.method() === 'POST') {
        const body = request.postDataJSON()
        saves.push(body)
        if (body.revision !== preferences.revision) {
          return route.fulfill({status: 409, json: {code: 'preferences_conflict', message: '请刷新偏好。'}})
        }
        Object.assign(preferences, body, {revision: body.revision + 1})
      }
      return route.fulfill({json: preferences})
    }
    if (path === '/api/notifications/verify-code') {
      expect(request.postDataJSON()).toEqual({})
      codes++
      return route.fulfill({json: {message: 'ok'}})
    }
    if (path === '/api/notifications/verify-email') {
      if (request.postDataJSON().code === '123456') {
        return route.fulfill({status: 400, json: {code: 'invalid_code', message: '验证码无效。'}})
      }
      expect(request.postDataJSON()).toEqual({code: '012345'})
      preferences.emailVerified = true
      return route.fulfill({json: preferences})
    }
    return route.fulfill({json: []})
  })
  await page.goto('/notifications')
  if (role === 'admin') {
    await expect(page.getByRole('heading', {name: '此账号无法使用订阅中心'})).toBeVisible()
  } else {
    const card = page.getByRole('article', {name: '订阅将在 3 天内到期'})
    await expect(card.getByRole('link', {name: '查看订阅'})).toHaveAttribute('href', '/subscriptions#subscription-demo')
  }
  const trigger = page.getByRole('button', {name: '通知偏好'})
  const modal = page.getByRole('dialog', {name: '通知偏好'})
  const toggle = (name: string) => modal.getByRole('switch', {name, exact: true})
  return {trigger, modal, toggle, saves, codeRequests: () => codes}
}

test('通知偏好可用键盘操作，验证邮箱保留未保存的站内信设置', async ({page}) => {
  const prefs = {...defaults, emailVerified: false, emailAvailable: true}
  const {trigger, modal, toggle, saves, codeRequests} = await mockInbox(page, 'user', prefs)
  await trigger.press('Enter')
  const expiry = toggle('订阅到期 · 邮件')
  const usage = toggle('流量用量 · 站内信')
  const save = modal.getByRole('button', {name: '保存偏好'})
  await expect(modal.getByRole('switch', {checked: true})).toHaveCount(5)
  await expect(modal.getByRole('switch', {disabled: true})).toHaveCount(5)
  await expect(expiry).toBeDisabled()
  await expect(save).toBeDisabled()
  for (const width of [320, 390, 860, 1440]) {
    await page.setViewportSize({width, height: 830})
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth &&
      [...document.querySelectorAll('[role=dialog]')].every(el => el.scrollWidth <= el.clientWidth)),
    '页面宽度 ' + width).toBe(true)
  }
  await usage.press('Space')
  await modal.getByRole('button', {name: '发送验证码'}).press('Enter')
  await expect(modal.getByRole('button', {name: /秒后重发/})).toBeDisabled()
  expect(codeRequests()).toBe(1)
  const input = modal.getByLabel('邮箱验证码')
  await input.fill('12345')
  await input.press('Enter')
  await expect(modal.getByRole('alert')).toHaveText('请输入 6 位数字验证码')
  await input.fill('123456')
  await input.press('Enter')
  await expect(modal.getByRole('alert')).toHaveText('验证码无效。')
  await input.fill('012345')
  await input.press('Enter')
  await expect(modal.getByText(/邮箱已验证/)).toBeVisible()
  await expect(usage).not.toBeChecked()
  await expiry.press('Space')
  await save.press('Enter')
  await expect(page.getByText('通知偏好已保存。')).toBeVisible()
  await expect(trigger).toBeFocused()
  expect(saves).toEqual([{...defaults, expiry: {inbox: true, email: true}, usage: {inbox: false, email: false}}])
  await trigger.press('Enter')
  await expect(expiry).toBeChecked()
  await expect(usage).not.toBeChecked()
  await expect(save).toBeDisabled()
  await page.keyboard.press('Escape')
  await expect(trigger).toBeFocused()
})

test('客服在邮件不可用时可退订，保存冲突须先重新加载', async ({page}) => {
  await page.addInitScript(() => localStorage.setItem('subkite.theme', 'light'))
  await page.setViewportSize({width: 320, height: 680})
  const prefs = {...defaults, emailVerified: true, emailAvailable: false, delivery: {inbox: false, email: true}}
  const {trigger, modal, toggle, saves} = await mockInbox(page, 'support', prefs)
  await trigger.click()
  await expect(modal.getByText(/邮件服务暂不可用/)).toBeVisible()
  await expect(modal.getByRole('button', {name: '发送验证码'})).toHaveCount(0)
  await expect(toggle('订阅到期 · 邮件')).toBeDisabled()
  const delivery = toggle('交付完成 · 邮件')
  await delivery.click()
  const save = modal.getByRole('button', {name: '保存偏好'})
  prefs.revision++
  prefs.ticket = {inbox: false, email: false}
  await save.click()
  await expect(modal.getByRole('alert')).toContainText('已在其他页面更改')
  await expect(save).toBeDisabled()
  await modal.getByRole('button', {name: '加载最新设置'}).click()
  await expect(toggle('工单进度 · 站内信')).not.toBeChecked()
  await expect(delivery).toBeChecked()
  await delivery.click()
  await save.click()
  await expect(modal).toHaveCount(0)
  expect(saves[1]).toEqual({...defaults, revision: 2, ticket: prefs.ticket, delivery: {inbox: false, email: false}})
})

test('管理员无个人通知偏好入口', async ({page}) => {
  const {trigger} = await mockInbox(page, 'admin', {...defaults, emailVerified: false, emailAvailable: true})
  await expect(trigger).toHaveCount(0)
})
