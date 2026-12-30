// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { randomUUID } from 'node:crypto'
import { expect, test, type Page } from '@playwright/test'
import type { AdminLine, LineInput, Panel, PanelInventory, PanelInventorySummary } from '../src/api/client'
import { adminURL } from './portals'

test.use({baseURL: adminURL})

const panelsPath = '/api/admin/panels'
const linesPath = '/api/admin/lines'
const syncedAt = '2026-12-01T00:00:00Z'
const ready: PanelInventorySummary = {
  status: 'ready', attemptedAt: syncedAt, syncedAt, nodeCount: 3, inboundCount: 6,
}
const failed: PanelInventorySummary = {...ready, status: 'timeout', attemptedAt: '2026-12-01T00:05:00Z'}

function panel(name: string, revision: number, inventory?: PanelInventorySummary): Panel {
  return {
    id: randomUUID(), name, origin: 'https://panel-' + revision + '.example.test', revision, inventory,
    enabled: true, hasBasePath: true, checkStatus: 'unchecked', checkedAt: '', latencyMs: 0,
  }
}

function snapshot(p: Panel): PanelInventory {
  const inbound = {protocol: 'vless', enabled: true, selectable: true}
  return {
    panelId: p.id, revision: p.revision,
    nodes: [
      {id: 1, name: '演示节点甲', enabled: true, status: 'online'},
      {id: 2, name: '演示节点乙', enabled: true, status: 'offline'},
      {id: 3, name: 'W'.repeat(48), enabled: false, status: 'unknown'},
    ],
    inbounds: [
      {...inbound, id: 10, nodeId: 0, port: 443, remark: '本地入口'},
      {...inbound, id: 11, nodeId: 1, port: 10443, remark: '备用入口'},
      {...inbound, id: 12, nodeId: 2, port: 8443, remark: p.name + '入口'},
      {...inbound, id: 13, nodeId: 3, port: 7443, remark: '节点停用', selectable: false},
      {...inbound, id: 14, nodeId: 1, port: 6443, remark: '暂停接入', enabled: false, selectable: false},
      {...inbound, id: 15, nodeId: -1, port: 5443, remark: '来源不明', selectable: false},
    ],
  }
}

function binding(p: Panel): AdminLine {
  return {
    code: 'BOUND', name: '已登记线路', panelId: p.id, panelName: p.name, inboundId: 10,
    revision: 3, enabled: true, planCount: 0, activePlanCount: 0,
  }
}

async function mockSite(page: Page, panels: Panel[], lines: AdminLine[] = [], read = snapshot) {
  const reads: string[] = [], writes: LineInput[] = []
  let unexpected = 0
  // Only serve local application assets and the explicitly mocked API. Never
  // let a browser contact a panel or send an unexpected write to a real API.
  await page.route('**/*', route => {
    const request = route.request()
    const {origin, pathname, search} = new URL(request.url())
    const reject = () => { unexpected++; return route.abort() }
    const json = (data: unknown) => route.fulfill({json: data})
    if (origin !== adminURL) return reject()
    if (!pathname.startsWith('/api/')) return request.method() === 'GET' ? route.continue() : reject()
    if (search) return reject()
    if (request.method() === 'GET') {
      if (pathname === '/api/setup') return json({initialized: true, database: 'sqlite'})
      if (pathname === '/api/site') return json({siteName: 'SubKite', registrationEnabled: true, orderingPaused: false})
      if (pathname === '/api/me') return json({id: 'admin', email: 'admin@example.test', role: 'admin'})
      if (pathname === panelsPath) return json(panels)
      if (pathname === linesPath) return json(lines)
      const panel = panels.find(p => pathname === panelsPath + '/' + p.id + '/inventory')
      if (panel) {
        reads.push(panel.id)
        return json(read(panel))
      }
    }
    const line = lines.find(item => pathname === linesPath + '/' + item.code)
    if (request.method() === 'POST' && (pathname === linesPath || line)) {
      const body: LineInput = request.postDataJSON()
      writes.push(body)
      const saved: AdminLine = {
        code: body.code, name: body.name, enabled: body.enabled, revision: body.revision + 1,
        panelId: body.panelId, panelName: panels.find(p => p.id === body.panelId)?.name ?? '',
        inboundId: body.inboundId, planCount: 0, activePlanCount: 0,
      }
      if (line) Object.assign(line, saved)
      else lines.push(saved)
      return json(saved)
    }
    return reject()
  })
  return {reads, writes, checkRequests: () => expect(unexpected).toBe(0)}
}

async function layout(page: Page) {
  for (const width of [1440, 1024, 881, 880, 390, 320]) {
    await page.setViewportSize({width, height: 800})
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth &&
      [...document.querySelectorAll('[role=dialog]')].every(el => el.scrollWidth <= el.clientWidth)),
    '页面宽度 ' + width).toBe(true)
  }
}

test('显式同步后可查节点和入站，失败仍可查看上次成功的清单，刷新不触发远程操作', async ({page}) => {
  const active = panel('演示主控', 3)
  const disabled = {...panel('已停用主控', 4), enabled: false}
  const {reads, writes, checkRequests} = await mockSite(page, [active, disabled], [binding(active)])
  const syncs: unknown[] = []
  let release!: () => void
  const pending = new Promise<void>(resolve => { release = resolve })
  await page.route(panelsPath + '/' + active.id + '/sync', async route => {
    const request = route.request()
    expect(request.method()).toBe('POST')
    syncs.push(request.postDataJSON())
    await pending
    active.revision++
    active.inventory = syncs.length === 1 ? ready : failed
    await route.fulfill({json: active})
  })
  await page.goto('/admin?view=panels')
  const card = page.getByRole('article', {name: active.name, exact: true})
  const button = (name: string) => card.getByRole('button', {name, exact: true})
  const inventory = card.getByRole('region', {name: '资源清单'})
  await expect(page.getByRole('article', {name: disabled.name}).getByRole('button', {name: '同步资源'})).toBeDisabled()
  await expect(button('同步资源')).toBeEnabled()
  expect(reads).toEqual([])
  expect(syncs).toEqual([])
  try {
    await button('同步资源').press('Enter')
    await expect(button('正在同步')).toBeDisabled()
  } finally {
    release()
  }
  await expect(card).toContainText('同步成功')
  await expect(card).toContainText('3 个远程节点 · 6 个入站')
  await expect(inventory).toContainText(active.name + '入口')
  await expect(inventory.getByRole('list', {name: '远程节点'}).getByRole('listitem')).toHaveCount(3)
  await expect(inventory).toContainText('已占用 · 已登记线路')
  await expect(inventory.getByRole('list', {name: '入站'}).getByRole('listitem')).toHaveCount(6)
  for (const label of ['主控本机', '远程节点', '在线', '离线', '已停用', /vless/i, '8443']) {
    await expect(inventory).toContainText(label)
  }
  expect(syncs).toEqual([{revision: 3}])
  const search = inventory.getByRole('searchbox', {name: '搜索节点或入站'})
  await search.fill('演示节点乙')
  await expect(inventory).not.toContainText('本地入口')
  await expect(inventory).toContainText(active.name + '入口')
  await search.fill('备用入口')
  await expect(inventory).toContainText('备用入口')
  await expect(inventory).not.toContainText(active.name + '入口')
  await search.fill('不存在的入站')
  await expect(inventory).toContainText('没有符合条件的资源')
  await search.clear()
  await expect(inventory).toContainText('本地入口')
  await layout(page)
  await button('收起资源').click()
  await expect(inventory).toBeHidden()
  await page.reload()
  await button('查看资源').click()
  await expect(inventory).toContainText(active.name + '入口')
  expect(syncs).toHaveLength(1)
  await button('同步资源').click()
  await expect(card).toContainText('同步失败')
  await expect(card.getByRole('alert')).toContainText('连接超时')
  await expect(card.getByRole('alert').locator('time')).toHaveAttribute('datetime', syncedAt)
  await expect(inventory).toBeHidden()
  await button('查看资源').click()
  await expect(inventory).toContainText(active.name + '入口')
  await expect(inventory).toContainText('历史快照 · 仅供查看')
  await expect(inventory).not.toContainText('可关联')
  expect(syncs).toEqual([{revision: 3}, {revision: 4}])
  expect(new Set(reads)).toEqual(new Set([active.id]))
  expect(writes).toEqual([])
  checkRequests()
})

test('切换主控清空同号入站，离线可选，停用、来源不明或已占用的资源禁止新绑定', async ({page}) => {
  const a = panel('主控甲', 4, ready), b = panel('主控乙', 8, ready)
  const stale = panel('同步异常', 9, failed)
  const disabled = {...panel('暂停使用', 10, ready), enabled: false}
  const {reads, writes, checkRequests} = await mockSite(page, [a, b, stale, disabled], [binding(b)])
  await page.goto('/admin?view=lines')
  await page.getByRole('button', {name: '外观主题'}).click()
  await page.getByRole('menuitemradio', {name: '浅色'}).click()
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light')
  await page.getByRole('button', {name: '新建线路'}).click()
  const dialog = page.getByRole('dialog')
  const master = dialog.getByRole('combobox', {name: '关联主控'})
  const inbound = dialog.getByRole('combobox', {name: '关联入站'})
  await dialog.getByLabel('线路代码').fill('DEMO')
  await dialog.getByLabel('线路名称').fill('演示线路')
  await dialog.getByLabel('操作原因').fill('选择模拟入站')
  for (const p of [stale, disabled]) {
    await expect(master.getByRole('option', {name: new RegExp(p.name)})).toBeDisabled()
  }
  await master.selectOption(a.id)
  await expect(inbound.getByRole('option', {name: /主控甲入口/})).toBeEnabled()
  await expect(inbound.getByRole('option', {name: /本地入口/})).toBeEnabled()
  await inbound.selectOption('12')
  await expect(inbound).toHaveValue('12')
  await master.selectOption(b.id)
  const offline = inbound.getByRole('option', {name: /主控乙入口/})
  await expect(offline).toBeEnabled()
  for (const label of ['#12', '演示节点乙', '离线', /vless/i, '8443']) await expect(offline).toContainText(label)
  await expect(inbound).toHaveValue('')
  const save = dialog.getByRole('button', {name: '保存线路'})
  await expect(save).toBeDisabled()
  await expect(inbound.getByRole('option', {name: /主控甲入口/})).toHaveCount(0)
  await expect(dialog.getByLabel('入站 ID', {exact: true})).toHaveCount(0)
  const occupied = inbound.getByRole('option', {name: /本地入口/})
  await expect(occupied).toBeDisabled()
  await expect(occupied).toContainText('已占用')
  for (const remark of ['节点停用', '暂停接入', '来源不明']) {
    await expect(inbound.getByRole('option', {name: new RegExp(remark)})).toBeDisabled()
  }
  await inbound.selectOption('12')
  await expect(save).toBeEnabled()
  await layout(page)
  await save.press('Enter')
  await expect(dialog).toBeHidden()
  await expect(page.getByRole('row').filter({hasText: 'DEMO'})).toContainText('主控乙 · #12')
  expect(writes).toEqual([{
    code: 'DEMO', name: '演示线路', enabled: true, revision: 0, reason: '选择模拟入站',
    panelId: b.id, inboundId: 12, panelRevision: 8,
  }])
  expect(new Set(reads)).toEqual(new Set([a.id, b.id]))
  checkRequests()
})

test('清单属于其他主控或版本过期时不允许保存新映射', async ({page}) => {
  const a = panel('主控甲', 5, ready), b = panel('主控乙', 6, ready)
  const {reads, writes, checkRequests} = await mockSite(page, [a, b], [], p => p === a
    ? {...snapshot(p), panelId: b.id} : {...snapshot(p), revision: p.revision - 1})
  await page.goto('/admin?view=lines')
  await page.getByRole('button', {name: '新建线路'}).click()
  const dialog = page.getByRole('dialog')
  for (const p of [a, b]) {
    await dialog.getByRole('combobox', {name: '关联主控'}).selectOption(p.id)
    await expect.poll(() => reads.includes(p.id)).toBe(true)
    await expect(dialog).toContainText('主控信息已变化，请重新载入后核对')
    await expect(dialog.getByRole('button', {name: '保存线路'})).toBeDisabled()
    await expect(dialog.getByRole('combobox', {name: '关联入站'})).toBeDisabled()
    await expect(dialog.getByLabel('入站 ID', {exact: true})).toHaveCount(0)
  }
  expect(writes).toEqual([])
  checkRequests()
})

test('同步失败后已有映射可保留或解除，改名不会清空关联', async ({page}) => {
  const p = panel('演示主控', 7, failed)
  const {writes, checkRequests} = await mockSite(page, [p], [binding(p)])
  await page.goto('/admin?view=lines')
  const row = page.getByRole('row').filter({hasText: 'BOUND'})
  const dialog = page.getByRole('dialog')
  for (const action of ['仅改名', '解除关联']) {
    await row.getByRole('button', {name: '编辑'}).click()
    const master = dialog.getByRole('combobox', {name: '关联主控'})
    await expect(master).toHaveValue(p.id)
    await expect(dialog).toContainText('此主控不可新关联')
    await expect(dialog.getByRole('combobox', {name: '关联入站'})).toHaveValue('10')
    if (action === '仅改名') await dialog.getByLabel('线路名称').fill('更名线路')
    else await master.selectOption('')
    await dialog.getByLabel('操作原因').fill(action)
    await dialog.getByRole('button', {name: '保存修改'}).click()
    await expect(dialog).toBeHidden()
  }
  expect(writes).toMatchObject([
    {revision: 3, name: '更名线路', panelId: p.id, inboundId: 10},
    {revision: 4, name: '更名线路', panelId: '', inboundId: 0},
  ])
  await expect(row).toContainText('纯模拟')
  checkRequests()
})
