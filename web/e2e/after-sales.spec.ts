// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, test, type Page } from '@playwright/test'
import type { Model, Order } from '../src/api/client'
import type { AfterSales, Refund } from '../src/after-sales'
import { adminURL } from './portals'

const now = '2026-12-01T03:04:05Z'
const order: Order = {
  id: 'purchase', kind: 'purchase', status: 'delivered', planName: '季度套餐', currency: 'CNY',
  amountMinor: '1000', createdAt: now, payBefore: now, reviewPending: 0, reviewReturned: 0,
  subscriptionId: 'example', lines: [], alipayAttempt: true, paymentLive: true,
}
const requested: Refund = {
  state: 'requested', revision: 1, amountMinor: order.amountMinor, currency: order.currency,
  access: 'frozen', reason: '仅管理员可见', createdAt: now, updatedAt: now,
}
const base: AfterSales = {canCompensate: false, canRequestRefund: false, compensations: []}

async function openService(page: Page, admin: boolean, target: Order, data: AfterSales,
  submit: (input: Model['RefundInput'] | Model['CompensationInput']) => AfterSales | 'offline' | 'conflict') {
  const root = admin ? '/api/admin/orders' : '/api/orders'
  const id = root + '/' + target.id
  const dialog = page.getByRole('dialog')
  await page.route(url => url.pathname.startsWith('/api/'), route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    const json = (value: unknown) => route.fulfill({json: value})
    if (path === '/api/site') return json({siteName: 'SubKite', registrationEnabled: true})
    if (path === '/api/setup') return json({initialized: true, database: 'sqlite'})
    if (path === '/api/me') return json({id: 'example', role: admin ? 'admin' : 'user', email: 'test@example.test'})
    if (path === root) return json(admin ? [{...target, ownerId: 'member'}, {...order, id: 'other'}] : [target])
    if (path === id) return json(target)
    if (path === id + '/events') return json({items: [], nextBefore: ''})
    if (path === id + '/after-sales') return json(data)
    if (request.method() === 'POST') {
      const input = request.postDataJSON()
      expect(path).toBe(id + (input.requestId ? '/compensate' : '/refund'))
      const result = submit(input)
      if (result === 'offline') return route.abort()
      if (result === 'conflict') return route.fulfill({status: 409, json: {code: 'conflict', message: '申请已处理'}})
      data = result
      target.refundState = data.refund?.state
      return json(result)
    }
    return json([])
  })
  await page.goto(admin ? adminURL + '/admin?view=orders' : '/orders')
  if (admin && target.refundState) {
    await page.getByRole('button', {name: '待处理退款 · 1'}).click()
    await expect(page.getByRole('button', {name: '查看进度'})).toHaveCount(1)
    await expect(page.getByRole('button', {name: '重新交付'})).toHaveCount(0)
  }
  await page.getByRole('button', {name: admin ? '查看进度' : '详情'}).first().click()
  await dialog.getByRole('button', {name: /订单售后/}).press('Enter')
  await expect(dialog.getByRole('heading', {name: '订单售后'})).toBeVisible()
  return dialog
}

test('用户申请整单退款后冻结服务，用户端不显示内部原因或审核按钮', async ({page}) => {
  const dialog = await openService(page, false, {...order}, {...base, canRequestRefund: true}, input => {
    expect(input).toEqual({action: 'request', reason: '购买错误', revision: 0, confirmLive: false})
    return {...base, refund: requested}
  })
  await dialog.getByRole('button', {name: '申请全额退款'}).click()
  await expect(dialog).toContainText('¥10.00')
  const submit = dialog.getByRole('button', {name: '提交申请'})
  await dialog.getByLabel('退款原因').fill('  错 ')
  await expect(submit).toBeDisabled()
  await dialog.getByLabel('退款原因').fill(' 购买错误 ')
  await submit.click()
  await expect(dialog).toContainText('交付与服务已冻结')
  await expect(dialog).not.toContainText('仅管理员可见')
  await expect(dialog.getByRole('button', {name: /批准|申请|驳回|发放/})).toHaveCount(0)
  await dialog.getByRole('button', {name: '返回订单'}).click()
  await expect(dialog).toContainText('退款待审核')
  await expect(dialog.getByText('查看我的订阅')).toHaveCount(0)
})

test('管理员筛选待处理退款，正式退款须显式确认金额，到账与回收进度分开', async ({page}) => {
  await page.setViewportSize({width: 320, height: 780})
  await page.emulateMedia({colorScheme: 'dark'})
  const dialog = await openService(page, true, {...order, status: 'partial', refundState: 'requested'},
    {...base, refund: requested}, input => {
      expect(input).toEqual({action: 'approve', reason: '确认无用量', revision: 1, confirmLive: true})
      return {...base, refund: {...requested, state: 'refunded', access: 'revoking', revision: 4}}
    })
  await expect(dialog).toContainText('仅管理员可见')
  await dialog.getByRole('button', {name: '批准退款'}).click()
  await dialog.getByLabel('操作原因').fill('确认无用量')
  const submit = dialog.getByRole('button', {name: '确认正式退款'})
  await expect(submit).toBeDisabled()
  await dialog.getByRole('checkbox', {name: '确认原路退回真实款项 ¥10.00'}).check()
  expect(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await submit.click()
  await expect(dialog).toContainText('已全额退款')
  await expect(dialog).toContainText('正在回收权限')
  await expect(dialog.getByRole('button', {name: /批准|申请|驳回|发放/})).toHaveCount(0)
  expect(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
})

test('退款结果不确定时只能查询原退款', async ({page}) => {
  const dialog = await openService(page, true, {...order, refundState: 'attention'},
    {...base, refund: {...requested, state: 'attention', revision: 5}}, input => {
      expect(input).toEqual({action: 'check', reason: '核实原退款', revision: 5, confirmLive: false})
      return {...base, refund: {...requested, state: 'verifying', revision: 6}}
    })
  await expect(dialog.getByRole('button', {name: /批准|申请|驳回/})).toHaveCount(0)
  await dialog.getByRole('button', {name: '重新查询退款'}).click()
  await dialog.getByLabel('操作原因').fill('核实原退款')
  await dialog.getByRole('button', {name: '确认重新查询退款'}).click()
  await expect(dialog).toContainText('正在核实退款结果')
})

test('退款被主控同步或用量阻止时仅暂停批准，核实后可继续', async ({page}) => {
  const data: AfterSales = {...base, refund: {...requested, approvalBlock: 'syncing'}}
  const dialog = await openService(page, true, {...order, refundState: 'requested'}, data,
    () => { throw new Error('只读核对不应发起退款') })
  const approve = dialog.getByRole('button', {name: '批准退款'})
  const reject = dialog.getByRole('button', {name: '驳回申请'})
  await expect(dialog).toContainText('正在等待主控确认')
  await expect(approve).toBeDisabled()
  await expect(reject).toBeEnabled()
  data.refund = {...requested, approvalBlock: 'usage'}
  await expect(dialog).toContainText('已产生用量')
  await expect(approve).toBeDisabled()
  await expect(reject).toBeEnabled()
  data.refund = {...requested}
  await dialog.getByRole('button', {name: '刷新售后'}).click()
  await expect(approve).toBeEnabled()
})

test('已到期未确认交付的补偿提示通过工单核实', async ({page}) => {
  const data: AfterSales = {...base, compensations: [{state: 'expired', days: 1, quotaBytes: '0', createdAt: now}]}
  const dialog = await openService(page, false, {...order}, data, () => { throw new Error('已到期不应重试') })
  await expect(dialog).toContainText('已到期，交付未确认')
  await expect(dialog).toContainText('请通过工单核实')
  await expect(dialog).not.toContainText('已生效')
})

test('另一管理员已处理退款时禁止直接重试旧审核', async ({page}) => {
  const data = {...base, refund: {...requested}}
  const dialog = await openService(page, true, {...order, refundState: 'requested'}, data, input => {
    expect(input).toEqual({action: 'reject', reason: '已使用服务', revision: 1, confirmLive: false})
    data.refund = {...requested, state: 'approved', revision: 2}
    return 'conflict'
  })
  await dialog.getByRole('button', {name: '驳回申请'}).click()
  await dialog.getByLabel('操作原因').fill('已使用服务')
  await dialog.getByRole('button', {name: '确认驳回申请'}).click()
  await expect(dialog).toContainText('售后状态已变更')
  await expect(dialog.getByRole('button', {name: '确认驳回申请'})).toHaveCount(0)
  await dialog.getByRole('button', {name: '查看最新记录'}).click()
  await expect(dialog).toContainText('退款已批准')
})

test('赠送订单可补偿流量，网络重试复用请求编号，待交付时不宣称已到账', async ({page}) => {
  let previous: string | undefined
  const dialog = await openService(page, true, {...order, gifted: true, alipayAttempt: false, paymentLive: false},
    {...base, canCompensate: true}, input => {
      if (!('requestId' in input)) throw new Error('应使用补偿接口')
      expect(input).toEqual({days: 0, quotaBytes: '2147483648', reason: '补偿流量', requestId: expect.any(String)})
      if (!previous) { previous = input.requestId; return 'offline' }
      expect(input.requestId).toBe(previous)
      return {...base, compensations: [{...input, state: 'pending', createdAt: now}]}
    })
  await dialog.getByRole('button', {name: '发放补偿'}).click()
  await dialog.getByLabel('补偿天数').fill('366')
  await expect(dialog).toContainText('请输入 1 至 365 的整数')
  await dialog.getByRole('button', {name: '增加流量'}).click()
  await dialog.getByLabel('补偿流量（GiB）').fill('2')
  await dialog.getByLabel('操作原因').fill('补偿流量')
  await dialog.getByRole('button', {name: '确认发放补偿'}).click()
  await expect(dialog.getByLabel('操作原因')).toBeDisabled()
  await dialog.getByRole('button', {name: '重试原操作'}).click()
  await expect(dialog).toContainText('增加 2 GiB')
  await expect(dialog).toContainText('后台处理中')
  await expect(dialog).not.toContainText('已生效')
})
