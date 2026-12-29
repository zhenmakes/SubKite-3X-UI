// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, test, type Page } from '@playwright/test'
import { readFile } from 'node:fs/promises'

test('页脚可在本地查看项目许可和归属声明', async ({page}) => {
  await page.goto('/')
  const footer = page.getByRole('contentinfo')
  for (const name of ['LICENSE', 'NOTICE']) {
    const href = '/' + name + '.txt'
    await expect(footer.locator(`a[href="${href}"]`)).toBeVisible()
    const file = await page.request.get(href)
    expect(file.status()).toBe(200)
    expect((await file.body()).equals(await readFile('../' + name))).toBe(true)
  }
})

test('套餐留白与风筝在手机、平板和桌面上都完整可见', async ({page}) => {
  await page.goto('/')
  const plan = page.locator('.plan-card').first()
  await expect(plan.getByRole('button', {name: '立即订阅'})).toBeEnabled()
  await page.evaluate(() => document.fonts.ready)
  for (const width of [320, 390, 490, 630, 700, 701, 768, 1024, 1440]) {
    await page.setViewportSize({width, height: 900})
    const view = await plan.evaluate(card => {
      const box = card.getBoundingClientRect()
      const title = card.querySelector('h2')!.getBoundingClientRect()
      const wings = [...card.querySelectorAll('svg.kite polygon')].map(p => p.getBoundingClientRect())
      return {
        centered: Math.abs(box.left - (innerWidth - box.right)) < 2,
        inset: title.left - box.left,
        titleSize: parseFloat(getComputedStyle(card.querySelector('h2')!).fontSize),
        kiteVisible: wings.length > 0 && wings.every(r => r.width > 0 && r.top > box.top &&
          r.bottom < box.bottom && r.left > box.left && r.right < box.right),
        overflow: document.documentElement.scrollWidth > innerWidth,
      }
    })
    expect(view, `套餐卡片宽度 ${width}`).toMatchObject({centered:true, kiteVisible:true, overflow:false})
    expect(view.inset).toBeGreaterThan(12)
    expect(view.titleSize).toBeGreaterThanOrEqual(24)
  }
  const question = page.locator('details').first()
  await question.locator('summary').click()
  await expect(question.locator('p')).toBeVisible()
})

async function expectTheme(page: Page, theme: 'dark' | 'light') {
  const root = page.locator('html')
  await expect(root).toHaveAttribute('data-theme', theme)
  await expect(root).toHaveCSS('color-scheme', theme)
  const color = await root.evaluate(el => getComputedStyle(el).getPropertyValue('--bg').trim())
  await expect(page.locator('meta[name="theme-color"]')).toHaveAttribute('content', color)
}

test('默认深色，记住手动选择并实时跟随系统', async ({page}) => {
  await page.emulateMedia({colorScheme: 'light'})
  await page.goto('/')
  const toggle = page.getByRole('button', {name: '外观主题'})
  const choice = (name: string) => page.getByRole('menuitemradio', {name})
  await expectTheme(page, 'dark')
  await toggle.click()
  await expect(choice('深色')).toBeChecked()
  await choice('浅色').click()
  await expectTheme(page, 'light')
  await page.emulateMedia({colorScheme: 'dark'})
  await page.reload()
  await expectTheme(page, 'light')

  await toggle.click()
  await expect(choice('浅色')).toBeChecked()
  await choice('跟随系统').click()
  await expectTheme(page, 'dark')
  await page.reload()
  await toggle.click()
  await expect(choice('跟随系统')).toBeChecked()
  await page.emulateMedia({colorScheme: 'light'})
  await expectTheme(page, 'light')
  await page.emulateMedia({colorScheme: 'dark'})
  await expectTheme(page, 'dark')
  await choice('深色').click()
  await page.emulateMedia({colorScheme: 'light'})
  await expectTheme(page, 'dark')
})

test('小屏主题菜单支持键盘、外部点击以及禁用本地存储的浏览器', async ({page}) => {
  await page.setViewportSize({width: 360, height: 740})
  await page.addInitScript(() => {
    Object.defineProperty(window, 'localStorage', {get() { throw new DOMException('Disabled', 'SecurityError') }})
  })
  await page.goto('/')
  const toggle = page.getByRole('button', {name: '外观主题'})
  const menu = page.getByRole('menu', {name: '外观主题'})
  await toggle.press('Enter')
  await expect(menu).toBeInViewport({ratio: 1})
  await expect(menu.getByRole('menuitemradio', {name: '深色'})).toBeFocused()
  await page.keyboard.press('ArrowUp')
  await expect(menu.getByRole('menuitemradio', {name: '跟随系统'})).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(menu).toBeHidden()
  await expect(toggle).toBeFocused()

  await toggle.press('ArrowDown')
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('Enter')
  await expectTheme(page, 'light')
  await expect(toggle).toBeFocused()
  await toggle.click()
  await expect(menu).toBeVisible()
  await page.mouse.click(8, 300)
  await expect(menu).toBeHidden()
  await expectTheme(page, 'light')
})
