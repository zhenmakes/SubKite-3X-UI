// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { adminURL } from './portals'
import { expect, test } from '@playwright/test'
import type { AuditEntry, AuditSearchInput } from '../src/api/client'

test.use({baseURL: adminURL})

// The selected calendar day is 23 hours long in this time zone.
test.use({timezoneId: 'America/New_York'})

test('审计历史按本地日期、操作和编号组合搜索，翻页、重试和重置不泄露筛选条件', async ({page}) => {
  const entry: AuditEntry = {
    id: '1', action: 'subscription.link_revoked', actor: 'operator@example.test',
    subject: 'subscription-123', detail: 'AA%_Test', createdAt: '2026-03-08T08:15:43Z',
  }
  const nextBefore = '9007199254740993'
  const searches: AuditSearchInput[] = []
  let fail = true, overview = 0
  await page.route('/api/**', route => {
    const request = route.request()
    const {pathname, search} = new URL(request.url())
    const json = (data: unknown, status = 200) => route.fulfill({json: data, status})
    if (pathname === '/api/setup') return json({initialized: true, database: 'sqlite'})
    if (pathname === '/api/me') return json({id: 'owner', email: 'owner@example.test', role: 'admin'})
    if (pathname === '/api/site') return json({siteName: 'SubKite', registrationEnabled: true, logoUrl: ''})
    if (pathname === '/api/notifications/unread') return json({unreadCount: 0})
    if (pathname === '/api/admin/overview') return json({
      database: 'sqlite', users: 1, disabledUsers: 0, orders: 0, paidOrders: 0, revenueMinor: '0',
      activeSubscriptions: 0, attentionOrders: 0, activePlans: 0,
    })
    if (pathname === '/api/admin/audit') {
      expect(request.method()).toBe('GET')
      overview++
      return json([entry])
    }
    if (pathname === '/api/admin/audit/search') {
      expect(request.method()).toBe('POST')
      expect(search).toBe('')
      const body: AuditSearchInput = request.postDataJSON()
      searches.push(body)
      if (body.query === '没有结果') return json({items: [], nextBefore: ''})
      if (body.query === '请求失败' && fail) return json({code: 'failed', message: '审计数据暂不可用'}, 503)
      if (body.before) return json({items: [{...entry, detail: '较早的记录'}], nextBefore: ''})
      const items = Object.keys(body).length ? [entry] : Array.from({length: 20}, (_, i) =>
        ({...entry, id: String(51 - i), actor: '', detail: '初始记录 ' + i}))
      return json({items, nextBefore})
    }
    return json([])
  })
  const button = (name: string) => page.getByRole('button', {name, exact: true})
  const query = page.getByRole('searchbox')
  const table = page.getByRole('table', {name: '审计日志'})
  await page.goto('/admin')
  await expect(page.getByText('撤销订阅链接')).toBeVisible()
  expect(overview).toBeGreaterThan(0)
  expect(searches).toHaveLength(0)
  await button('查看日志').press('Enter')
  await expect(table.locator('tbody tr')).toHaveCount(20)
  await expect(table.getByText('系统')).toHaveCount(20)
  expect(searches[0]).toEqual({})
  await expect(button('上一页')).toBeDisabled()
  await button('下一页').click()
  await expect(table.getByText('较早的记录')).toBeVisible()
  expect(searches.at(-1)).toEqual({before: nextBefore})
  await expect(button('下一页')).toBeDisabled()
  await query.fill('  AA%_Test  ')
  await expect(table.getByText(entry.detail)).toBeVisible()
  await expect(button('上一页')).toBeDisabled()
  expect(searches.at(-1)).toEqual({query: entry.detail})
  await page.getByRole('combobox', {name: '操作类型'}).selectOption({label: '撤销订阅链接'})
  await page.getByLabel('对象编号', {exact: true}).fill('  ' + entry.subject + '  ')
  await page.getByLabel('开始日期').fill('2026-03-08')
  await page.getByLabel('结束日期').fill('2026-03-07')
  await expect(page.getByRole('alert')).toContainText('结束日期不能早于开始日期')
  await expect(button('查询')).toBeDisabled()
  await page.getByLabel('结束日期').fill('2026-03-08')
  await button('查询').click()
  const criteria = {query: entry.detail, action: entry.action, subject: entry.subject,
    from: '2026-03-08T05:00:00.000Z', until: '2026-03-09T04:00:00.000Z'}
  await expect(table.getByText('撤销订阅链接')).toBeVisible()
  expect(searches.at(-1)).toEqual(criteria)
  await button('下一页').click()
  await expect(table.getByText('较早的记录')).toBeVisible()
  expect(searches.at(-1)).toEqual({...criteria, before: nextBefore})
  await button('上一页').click()
  await expect(table.getByText('04:15:43', {exact: false})).toBeVisible()
  expect(searches.at(-1)).toEqual(criteria)
  await expect(page).toHaveURL(adminURL + '/admin?view=audit')
  expect(await page.evaluate(() => JSON.stringify([localStorage, sessionStorage]))).not.toContain(entry.detail)
  for (const width of [320, 390, 720, 1024, 1440]) {
    await page.setViewportSize({width, height: 820})
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  }
  await query.fill('没有结果')
  await expect(page.getByText('没有符合条件的记录')).toBeVisible()
  await query.fill('请求失败')
  await expect(page.getByRole('alert')).toContainText('审计数据暂不可用')
  fail = false
  await button('重试').click()
  await expect(table.getByText(entry.detail)).toBeVisible()
  const count = searches.length
  await button('刷新').click()
  await expect.poll(() => searches.length).toBeGreaterThan(count)
  expect(searches.at(-1)).toEqual({...criteria, query: '请求失败'})
  await button('重置').press('Enter')
  await expect(query).toBeFocused()
  await expect(query).toHaveValue('')
  await expect(table.locator('tbody tr')).toHaveCount(20)
  expect(searches.at(-1)).toEqual({})
})
