// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, test, type Page } from '@playwright/test'
import type { Plan } from '../src/api/client'

const basic: Plan = {
  id: 'small', revision: '1', name: '轻量套餐', days: 30, priceMinor: '1099', currency: 'CNY',
  quotaBytes: '4294967296', topupBytes: '1073741824', topupMinor: '125', lines: ['模拟一', '模拟二'],
}
const regular: Plan = {
  ...basic, id: 'regular', name: '标准套餐', priceMinor: '2255', days: 45,
  quotaBytes: '8589934592', topupMinor: '300', topupBytes: '2147483648', lines: ['模拟三'],
}
const extended: Plan = {
  ...basic, id: 'extended', name: '长名称' + 'X'.repeat(45), days: 90, priceMinor: '3801',
  quotaBytes: '17179869184', lines: Array.from({length: 16}, (_, i) => '演示' + (i + 1) + 'L'.repeat(42)),
}

async function openCatalog(page: Page, plans: Plan[], orderingPaused = false) {
  let reads = 0, writes = 0
  await page.route('/api/**', route => {
    const request = route.request()
    const {pathname} = new URL(request.url())
    if (request.method() !== 'GET') writes++
    if (pathname === '/api/setup') return route.fulfill({json: {initialized: true, database: 'sqlite'}})
    if (pathname === '/api/site') return route.fulfill({json: {
      siteName: 'SubKite', logoUrl: '', registrationEnabled: true, orderingPaused,
    }})
    if (pathname === '/api/me') return route.fulfill({status: 401, json: {}})
    if (pathname === '/api/plans') {
      reads++
      return route.fulfill({json: plans})
    }
    return route.fulfill({status: 404, json: {}})
  })
  await page.goto('/')
  await expect(page.getByRole('region', {name: '套餐详情'})).toBeVisible()
  return () => ({reads, writes})
}

test('从当前套餐开始比较，切换对比项并选回首页，不发起购买', async ({page}) => {
  const requests = await openCatalog(page, [basic, regular, extended])
  const group = page.getByRole('group', {name: '选择套餐'})
  await group.getByRole('button', {name: /标准套餐/}).click()
  const before = requests()
  const compare = page.getByRole('button', {name: '比较套餐'})
  const dialog = page.getByRole('dialog', {name: '比较套餐'})
  await compare.press('Enter')
  await expect(dialog).toBeVisible()
  const headers = dialog.getByRole('columnheader')
  await expect(headers.nth(1)).toContainText(regular.name)
  await expect(headers.nth(2)).toContainText(basic.name)
  const values = (label: string) => dialog.getByRole('row').filter({
    has: page.getByRole('rowheader', {name: label, exact: true}),
  }).getByRole('cell')
  await expect(values('价格')).toHaveText(['¥22.55', '¥10.99'])
  await expect(values('有效期')).toHaveText(['45 天', '30 天'])
  await expect(values('共享流量')).toHaveText(['8 GiB', '4 GiB'])
  await expect(values('加购价格')).toHaveText(['¥3.00', '¥1.25'])
  await expect(values('加购容量')).toHaveText(['2 GiB', '1 GiB'])
  await expect(values('套餐线路').nth(1).getByRole('listitem')).toHaveText(basic.lines)
  await page.keyboard.press('Escape')
  await expect(compare).toBeFocused()
  await expect(group.getByRole('button', {pressed: true})).toContainText(regular.name)
  await compare.click()
  const selector = dialog.getByRole('combobox', {name: '对比套餐'})
  await expect(selector.getByRole('option')).toHaveCount(2)
  await selector.selectOption(extended.id)
  await expect(headers.nth(2)).toContainText(extended.name)
  await expect(values('价格')).toHaveText(['¥22.55', '¥38.01'])
  await dialog.getByRole('button', {name: '选择对比套餐'}).click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(group.getByRole('button', {pressed: true})).toContainText(extended.name)
  await expect(page.getByRole('region', {name: '套餐详情'}).getByRole('heading')).toHaveText(extended.name)
  await expect(page.getByRole('button', {name: '立即订阅'})).toBeEnabled()
  expect(requests()).toEqual({...before, writes: 0})
})

test('窄屏浅色下可查看全部线路，切换套餐仍保留暂停下单', async ({page}) => {
  await page.setViewportSize({width: 320, height: 640})
  const requests = await openCatalog(page, [basic, extended], true)
  await page.getByRole('button', {name: '外观主题'}).click()
  await page.getByRole('menuitemradio', {name: '浅色'}).click()
  await page.getByRole('button', {name: '比较套餐'}).click()
  const dialog = page.getByRole('dialog', {name: '比较套餐'})
  await expect(dialog.getByRole('combobox')).toHaveCount(0)
  await dialog.locator('summary').press('Enter')
  await expect(dialog.locator('details li')).toHaveText(extended.lines)
  expect(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await dialog.getByRole('button', {name: '选择对比套餐'}).click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page.getByRole('button', {name: '暂停下单'})).toBeDisabled()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  expect(requests().writes).toBe(0)
})

test('只有一款套餐时不展示比较入口', async ({page}) => {
  await openCatalog(page, [basic])
  await expect(page.getByRole('button', {name: '比较套餐'})).toHaveCount(0)
  await expect(page.getByRole('group', {name: '选择套餐'})).toHaveCount(0)
})
