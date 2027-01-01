// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, type Page } from '@playwright/test'
import { test, submitAndGrant } from './grant'
import { randomUUID } from 'node:crypto'
import type { Notification } from '../src/api/client'

async function register(page: Page) {
  const password = randomUUID()
  const dialog = page.getByRole('dialog')
  await page.locator('.site-header').getByRole('button', {name: '注册', exact: true}).click()
  await dialog.getByRole('textbox', {name: '邮箱地址'}).fill(randomUUID() + '@example.test')
  try { await dialog.locator('input[type=password]').fill(password) }
  catch { throw new Error('注册密码输入框不可用') }
  await dialog.getByRole('button', {name: '注册并登录', exact: true}).click()
  await expect(dialog).toBeHidden()
  return password
}

test('注册、获赠、签发订阅后查看通知并标记已读，换账号后不显示旧数据', async ({page, grantAdmin}) => {
  const entry = page.getByRole('link', {name: /站内通知/})
  const dialog = page.getByRole('dialog')
  const button = (name: string) => page.getByRole('button', {name, exact: true})
  await page.goto('/notifications')
  await expect(page.getByRole('heading', {name: '登录后查看账户信息'})).toBeVisible()
  await expect(entry).toHaveCount(0)
  const password = await register(page)
  await expect(page.getByRole('heading', {name: '暂无通知'})).toBeVisible()
  await page.getByRole('link', {name: '选购套餐'}).click()
  await button('立即订阅').click()
  await submitAndGrant(page, grantAdmin)
  await dialog.getByRole('link', {name: '查看我的订阅'}).click()
  await expect(entry).toHaveAccessibleName('站内通知，2 条未读')
  await button('获取订阅链接').click()
  try { await dialog.locator('input[type=password]').fill(password) }
  catch { throw new Error('验证密码输入框不可用') }
  await dialog.getByRole('button', {name: '获取订阅链接'}).click()
  await expect(dialog.getByRole('button', {name: '复制链接'})).toBeVisible()
  await button('关闭').click()
  await expect(entry).toHaveAccessibleName('站内通知，3 条未读')
  await entry.press('Enter')
  await expect(page.getByRole('article')).toHaveCount(3)
  await expect(page.getByRole('article', {name: '管理员已赠送权益'})).toBeVisible()
  await expect(page.getByRole('article', {name: /付款|入账/})).toHaveCount(0)
  const delivered = page.getByRole('article', {name: '订单已交付'})
  await delivered.getByRole('button', {name: '查看订单'}).click()
  await expect(dialog.getByText('已交付', {exact: true})).toBeVisible()
  await page.keyboard.press('Escape')
  await delivered.getByRole('button', {name: '标为已读'}).click()
  await expect(delivered.getByText('已读', {exact: true})).toBeVisible()
  await expect(entry).toHaveAccessibleName('站内通知，2 条未读')
  await page.getByRole('button', {name: /仅未读/}).click()
  await expect(page.getByRole('article')).toHaveCount(2)
  await button('全部标为已读').click()
  await expect(page.getByRole('heading', {name: '没有未读通知'})).toBeVisible()
  await expect(entry).toHaveAccessibleName('站内通知')
  await button('查看全部通知').click()
  await expect(page.getByText('已读', {exact: true})).toHaveCount(3)
  await page.getByRole('article', {name: '订阅链接已签发'}).getByRole('link', {name: '查看订阅'}).click()
  await expect(page.locator('.subscription')).toBeFocused()
  await entry.click()
  await expect(page.getByRole('article')).toHaveCount(3)
  const preference = dialog.getByRole('switch', {name: '订阅到期 · 站内信'})
  await button('通知偏好').click()
  await expect(preference).toBeChecked()
  await expect(dialog.getByRole('switch', {name: '订阅到期 · 邮件'})).toBeDisabled()
  await preference.click()
  await button('保存偏好').click()
  await expect(page.getByText('通知偏好已保存。')).toBeVisible()
  await page.reload()
  await button('通知偏好').click()
  await expect(preference).toHaveAttribute('aria-checked', 'false')
  await button('取消').click()
  await button('退出登录').click()
  await expect(page.getByRole('heading', {name: '登录后查看账户信息'})).toBeVisible()
  await expect(entry).toHaveCount(0)
  await register(page)
  await expect(page.getByRole('heading', {name: '暂无通知'})).toBeVisible()
  await expect(page.getByRole('article')).toHaveCount(0)
  await expect(entry).toHaveAccessibleName('站内通知')
  await button('通知偏好').click()
  await expect(preference).toBeChecked()
})

test('通知列表按十进制游标加载，重试不丢失原页，全部已读保留并发新通知', async ({page}) => {
  const latest = 9007199254741993n
  const records: Notification[] = Array.from({length: 22}, (_, i) => ({
    id: String(latest - BigInt(i)), resourceId: 'mock-order', kind: 'delivery.partial',
    read: false, createdAt: '2026-11-19T03:14:45Z', label: i ? '测试套餐 ' + i : 'W'.repeat(48),
  }))
  let failed = false
  const count = () => records.filter(item => !item.read).length
  await page.route('/api/**', route => {
    const request = route.request()
    const {pathname: path, searchParams} = new URL(request.url())
    if (path === '/api/setup') return route.fulfill({json: {initialized: true, database: 'sqlite'}})
    if (path === '/api/site') return route.fulfill({json: {siteName: 'SubKite', logoUrl: '', registrationEnabled: true}})
    if (path === '/api/me') return route.fulfill({json: {id: 'user', role: 'user', email: 'test@example.test'}})
    if (path === '/api/notifications/unread') return route.fulfill({json: {unreadCount: count()}})
    if (path === '/api/notifications') {
      const before = searchParams.get('before')
      const unread = searchParams.get('unread') === 'true'
      if (before && !failed) {
        failed = true
        expect(before).toBe(String(latest - 19n))
        return route.fulfill({status: 503, json: {code: 'unavailable', message: '暂时无法加载'}})
      }
      const matching = records.filter(n => (!unread || !n.read) && (!before || BigInt(n.id) < BigInt(before)))
      return route.fulfill({json: {
        items: matching.slice(0, 20), unreadCount: count(), nextBefore: matching.length > 20 ? matching[19].id : '',
      }})
    }
    if (path === '/api/notifications/read-all') {
      expect(request.method()).toBe('POST')
      expect(request.postDataJSON()).toEqual({throughId: String(latest)})
      records.forEach(item => { item.read = true })
      records.unshift({...records[0], id: String(latest + 1n), read: false, label: '操作期间新到的通知'})
      return route.fulfill({json: {message: '已标为已读'}})
    }
    return route.fulfill({json: []})
  })
  await page.goto('/notifications')
  const rows = page.getByRole('article')
  await expect(rows).toHaveCount(20)
  for (const width of [1440, 950, 881, 810, 741, 740, 390, 320]) {
    await page.setViewportSize({width, height: 850})
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), '宽度 ' + width).toBe(true)
  }
  await page.getByRole('button', {name: '外观主题'}).click()
  await page.getByRole('menuitemradio', {name: '浅色'}).click()
  await page.getByRole('button', {name: '加载更多'}).press('Enter')
  await expect(page.getByRole('alert')).toContainText('暂时无法加载')
  await expect(rows).toHaveCount(20)
  await page.getByRole('button', {name: '重试'}).click()
  await expect(rows).toHaveCount(22)
  await expect(rows.last()).toContainText('测试套餐 21')
  await page.getByRole('button', {name: '全部标为已读'}).press('Enter')
  await expect(page.getByRole('link', {name: '站内通知，1 条未读'})).toBeVisible()
  await page.getByRole('button', {name: /仅未读/}).click()
  await expect(rows).toHaveCount(1)
  await expect(rows.first()).toContainText('操作期间新到的通知')
})
