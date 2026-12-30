// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, test } from '@playwright/test'
import { goToAdminView, openAdminMenu } from './admin-nav'
import { adminURL } from './portals'

test.use({baseURL: adminURL})

test.beforeEach(async ({page}) => {
  await page.route('/api/**', route => {
    const path = new URL(route.request().url()).pathname
    const json = (data: unknown) => route.fulfill({json: data})
    if (path === '/api/site') return json({siteName: 'SubKite', registrationEnabled: true})
    if (path === '/api/setup') return json({initialized: true, database: 'sqlite'})
    if (path === '/api/me') return json({id: 'operator', role: 'admin', email: 'operator@example.test'})
    if (path === '/api/admin/overview') return json({
      database: 'sqlite', users: 0, disabledUsers: 0, orders: 0, paidOrders: 0, revenueMinor: '0',
      activeSubscriptions: 0, attentionOrders: 0, activePlans: 0,
    })
    if (path === '/api/admin/audit/search') return json({items: [], nextBefore: ''})
    return json([])
  })
})

test('侧栏按业务分组，折叠后可键盘导航并保留页面和偏好', async ({page}) => {
  await page.goto('/')
  const nav = await openAdminMenu(page)
  const button = (name: string) => page.getByRole('button', {name, exact: true})
  const current = nav.locator('a[aria-current=page]')
  await expect(nav.getByRole('link')).toHaveCount(12)
  await expect(current).toHaveAccessibleName('运营总览')
  for (const [name, labels] of [
    ['业务管理', ['用户管理', '套餐管理', '订单管理', '付款核对', '订阅管理', '工单管理']],
    ['资源管理', ['线路管理', '面板管理']],
    ['系统管理', ['支付渠道', '审计日志', '系统设置']],
  ] as const) {
    await expect(nav.getByRole('group', {name}).getByRole('link')).toHaveText([...labels])
  }
  await button('收起侧栏').click()
  await expect(button('展开侧栏')).toHaveAttribute('aria-expanded', 'false')
  expect((await nav.boundingBox())!.width).toBeLessThan(80)
  await goToAdminView(page, '订单管理', true)
  await expect(page).toHaveURL(adminURL + '/admin?view=orders')
  await page.reload()
  await expect(button('展开侧栏')).toBeVisible()
  await expect(current).toHaveAccessibleName('订单管理')
  await button('外观主题').click()
  await expect(page.getByRole('menu')).toBeInViewport({ratio: 1})
  await page.keyboard.press('Escape')
  await goToAdminView(page, '线路管理')
  await page.goBack()
  await expect(current).toHaveAccessibleName('订单管理')
  await page.goForward()
  await expect(current).toHaveAccessibleName('线路管理')
  await page.getByRole('link', {name: '账户安全'}).click()
  await expect(current).toHaveCount(0)
  await expect(page.getByRole('heading', {level: 1})).toHaveText('账户安全')
  await button('展开侧栏').click()
  await goToAdminView(page, '运营总览')
  await page.getByRole('button', {name: /待跟进订单/}).click()
  await expect(current).toHaveAccessibleName('订单管理')
  await page.goto('/admin?view=unknown')
  await expect(current).toHaveAccessibleName('运营总览')
})

test('窄屏抽屉支持关闭和恢复焦点，短屏能访问最后一项，切换到桌面时收起', async ({page}) => {
  await page.setViewportSize({width: 320, height: 568})
  await page.goto('/admin')
  const toggle = page.getByRole('button', {name: '打开导航菜单'})
  const drawer = page.getByRole('dialog', {name: '导航菜单'})
  await openAdminMenu(page)
  await drawer.getByRole('button', {name: '外观主题'}).click()
  await expect(drawer.getByRole('menu')).toBeInViewport({ratio: 1})
  await page.keyboard.press('Escape')
  await expect(drawer.getByRole('menu')).toBeHidden()
  await expect(drawer).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(drawer).toBeHidden()
  await expect(toggle).toBeFocused()
  await goToAdminView(page, '审计日志')
  await openAdminMenu(page)
  const active = drawer.getByRole('link', {name: '审计日志'})
  await expect(active).toHaveAttribute('aria-current', 'page')
  await expect(active).toBeFocused()
  await expect(active).toBeInViewport()
  await drawer.getByRole('link', {name: '账户安全'}).click()
  await expect(drawer).toBeHidden()
  await expect(page.getByRole('heading', {level: 1})).toHaveText('账户安全')
  await openAdminMenu(page)
  await page.setViewportSize({width: 881, height: 768})
  await expect(drawer).toBeHidden()
  await expect(toggle).toBeHidden()
  await goToAdminView(page, '运营总览')
})
