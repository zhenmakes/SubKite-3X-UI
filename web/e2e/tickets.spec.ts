// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, test, type Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import type { Subscription, TicketDetail, TicketInput, TicketReply } from '../src/api/client'

function button(page: Page, name: string) {
  return page.getByRole('button', {name, exact: true})
}

async function send(page: Page, body: string, close = false) {
  await page.getByRole('textbox', {name: '回复内容'}).fill(body)
  if (close) await page.getByRole('checkbox', {name: '同时关闭工单'}).check()
  await button(page, close ? '回复并关闭' : '发送回复').click()
  await expect(page.getByRole('list', {name: '沟通记录'}).getByText(body, {exact: true})).toBeVisible()
}

test('订单和订阅可发起工单，客服回复、结单后从通知查看完整对话', async ({page, browser, baseURL}) => {
  const email = process.env.SUBKITE_TEST_ADMIN_EMAIL
  const password = process.env.SUBKITE_TEST_ADMIN_PASSWORD
  test.skip(!email || !password, '隔离测试管理员未配置')
  const headers = {'X-Requested-With': 'XMLHttpRequest'}
  const data = {email: randomUUID() + '@example.test', password: randomUUID()}
  expect((await page.request.post('/api/auth/register', {headers, data})).ok()).toBeTruthy()
  const order = await page.request.post('/api/orders', {headers, data: {kind: 'purchase', planId: 'duo', requestId: randomUUID()}})
  expect(order.ok()).toBeTruthy()
  const {id} = await order.json()
  const payment = await page.request.post('/api/orders/' + id + '/pay', {headers})
  expect(payment.ok()).toBeTruthy()
  const {subscriptionId} = await payment.json()
  await expect.poll(async () => {
    const list: Subscription[] = await (await page.request.get('/api/subscriptions')).json()
    return list.find(sub => sub.id === subscriptionId)?.status
  }).toBe('active')

  await page.goto('/orders')
  await button(page, '详情').click()
  await page.getByRole('link', {name: '就此订单新建工单'}).click()
  const selection = page.getByRole('combobox', {name: '关联项目'})
  await expect(selection).toHaveValue('order-' + id)
  const subject = '测试订单咨询 ' + randomUUID()
  await page.getByRole('textbox', {name: '工单主题'}).fill(subject)
  await page.getByRole('textbox', {name: '问题描述'}).fill('请问在哪里查看订阅？')
  await button(page, '提交工单').click()
  const title = page.getByRole('heading', {name: subject})
  await expect(title).toBeVisible()
  await expect(page.getByText('订单 ' + id, {exact: true})).toBeVisible()

  const staff = await browser.newContext({baseURL})
  try {
    expect((await staff.request.post('/api/auth/login', {headers, data: {email, password}})).ok()).toBeTruthy()
    const admin = await staff.newPage()
    await admin.goto('/admin')
    await button(admin, '工单管理').click()
    await button(admin, '待客服回复').click()
    await expect(admin.getByText(/待我回复\s*[1-9]/)).toBeVisible()
    await admin.getByRole('button', {name: subject}).click()
    await expect(admin.getByText('请问在哪里查看订阅？')).toBeVisible()
    await send(admin, '请打开我的订阅。')

    const notices = page.getByRole('link', {name: /站内通知/})
    await notices.click()
    await page.getByRole('article', {name: '客服已回复工单'}).getByRole('link', {name: '查看工单'}).click()
    await expect(title).toBeVisible()
    await expect(page.getByText('请打开我的订阅。')).toBeVisible()
    await send(page, '已经找到，谢谢。')

    await button(admin, '刷新').click()
    await expect(admin.getByText('已经找到，谢谢。')).toBeVisible()
    await send(admin, '问题已解决，现关闭工单。', true)
    await notices.click()
    await page.getByRole('article', {name: '工单已关闭'}).getByRole('link', {name: '查看工单'}).click()
    await expect(title).toBeVisible()
    await expect(page.getByRole('list', {name: '沟通记录'}).getByRole('listitem')).toHaveCount(4)
    await expect(page.getByText('问题已解决，现关闭工单。')).toBeVisible()
    await expect(page.getByRole('textbox', {name: '回复内容'})).toHaveCount(0)
  } finally {
    await staff.close()
  }
  await page.getByRole('link', {name: '我的订阅'}).click()
  await page.getByRole('link', {name: '新建工单'}).click()
  await expect(selection).toHaveValue('subscription-' + subscriptionId)
  await page.getByRole('textbox', {name: '工单主题'}).fill('测试订阅咨询')
  await page.getByRole('textbox', {name: '问题描述'}).fill('请问如何查看余量？')
  await button(page, '提交工单').click()
  await expect(page.getByText('订阅 ' + subscriptionId, {exact: true})).toBeVisible()
  await send(page, '已自行解决。', true)
  await button(page, '返回工单列表').click()
  await button(page, '已关闭').click()
  await expect(page.getByRole('button', {name: '测试订阅咨询'})).toBeVisible()
  await expect(page.getByRole('button', {name: subject})).toBeVisible()
})

test('工单游标、网络重试与并发更新保留草稿，退出账户清除内容', async ({page}) => {
  const createdAt = '2026-12-01T02:15:45Z'
  const ticket = {
    id: 'current', subject: '专项咨询', status: 'waiting_staff', revision: 1,
    createdAt, updatedAt: createdAt, resourceType: 'none', resourceId: '',
  }
  const detail: TicketDetail = {ticket, messages: [{revision: 1, staff: false, body: '咨询正文', kind: 'created', createdAt}]}
  const rows = Array.from({length: 20}, (_, i) => ({...ticket, id: String(i), subject: '工单 ' + i}))
  const before = '9007199254740999'
  const creations: TicketInput[] = []
  const replies: TicketReply[] = []
  let second = false
  await page.route('/api/**', route => {
    const request = route.request()
    const {pathname, searchParams} = new URL(request.url())
    const json = (data: unknown, status = 200) => route.fulfill({json: data, status})
    if (pathname === '/api/setup') return json({initialized: true, database: 'sqlite'})
    if (pathname === '/api/site') return json({siteName: 'SubKite', registrationEnabled: true})
    if (pathname === '/api/me') return json({id: second ? 'other' : 'first', role: 'user', email: 'test@example.test'})
    if (pathname === '/api/notifications/unread') return json({unreadCount: 0})
    if (pathname === '/api/auth/logout') return json({message: '退出成功'})
    if (pathname === '/api/tickets') {
      if (request.method() === 'POST') {
        creations.push(request.postDataJSON())
        return creations.length === 1 ? route.abort() : json(detail)
      }
      if (searchParams.get('status') === 'closed') return json({items: [], waitingCount: 1, nextBefore: ''})
      if (searchParams.has('before')) {
        expect(searchParams.get('before')).toBe(before)
        return json({items: [ticket], waitingCount: 1, nextBefore: ''})
      }
      return json({items: rows, waitingCount: 1, nextBefore: before})
    }
    if (pathname === '/api/tickets/current') {
      return second ? json({code: 'missing', message: '工单不存在'}, 404) : json(detail)
    }
    if (pathname === '/api/tickets/current/reply') {
      replies.push(request.postDataJSON())
      if (replies.length === 1) return route.abort()
      const closed = replies.length === 3
      ticket.status = closed ? 'closed' : 'waiting_user'
      detail.messages.push({revision: ++ticket.revision, createdAt, staff: true,
        kind: closed ? 'closed' : 'replied', body: closed ? '客服已关闭' : '客服新消息'})
      return json({code: 'ticket_conflict', message: '工单状态已变更'}, 409)
    }
    return json([])
  })
  await page.goto('/tickets')
  const list = page.getByRole('region', {name: '工单列表'})
  await expect(list.getByRole('listitem')).toHaveCount(20)
  await button(page, '加载更多').click()
  await expect(list.getByRole('listitem')).toHaveCount(21)
  await button(page, '已关闭').press('Enter')
  await expect(page.getByRole('heading', {name: '没有符合条件的工单'})).toBeVisible()
  await page.setViewportSize({width: 320, height: 800})
  await button(page, '新建工单').press('Enter')
  await page.getByRole('textbox', {name: '工单主题'}).fill(ticket.subject)
  const description = page.getByRole('textbox', {name: '问题描述'})
  await description.fill('https://example.test/sub/sample')
  const create = button(page, '提交工单')
  await create.click()
  await expect(page.getByRole('alert')).toContainText('请勿填写')
  expect(creations).toHaveLength(0)
  await description.fill('咨询正文')
  await create.click()
  await expect(page.getByRole('alert')).toContainText('未收到服务器响应')
  await create.click()
  await expect(page.getByRole('heading', {name: ticket.subject})).toBeVisible()
  expect(creations).toHaveLength(2)
  expect(creations[0]).toMatchObject({subject: ticket.subject, resourceType: 'none', resourceId: '', body: '咨询正文'})
  expect(creations[0].requestId.length).toBeGreaterThanOrEqual(8)
  expect(creations[0]).toEqual(creations[1])

  const draft = '草稿请保留'
  const input = page.getByRole('textbox', {name: '回复内容'})
  await input.fill(draft)
  const reply = button(page, '发送回复')
  await reply.click()
  await expect(page.getByRole('alert')).toContainText('未收到服务器响应')
  await reply.click()
  await expect(page.getByText('客服新消息')).toBeVisible()
  await expect(page.getByRole('alert')).toContainText('草稿已保留')
  await expect(input).toHaveValue(draft)
  expect(replies[0]).toEqual(replies[1])
  await reply.click()
  await expect(page.getByText('客服已关闭')).toBeVisible()
  await expect(page.getByRole('textbox', {name: '未发送的草稿'})).toHaveValue(draft)
  await expect(reply).toHaveCount(0)
  expect(replies[2]).toMatchObject({body: draft, revision: 2, close: false})
  expect(replies[2].requestId).not.toEqual(replies[1].requestId)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  const storage = await page.evaluate(() => JSON.stringify([localStorage, sessionStorage, location.href]))
  expect(storage).not.toContain(draft)
  expect(storage).not.toContain('咨询正文')
  await button(page, '退出登录').click()
  await expect(page.getByRole('heading', {name: '登录后查看账户信息'})).toBeVisible()
  await expect(page.getByRole('textbox', {name: '未发送的草稿'})).toHaveCount(0)
  second = true
  await page.reload()
  await expect(page.getByRole('alert')).toContainText('工单不存在')
  await expect(page.getByText('咨询正文')).toHaveCount(0)
})

test('工单关联按本人可用项目校验，创建冲突刷新列表，访问被撤销时隐藏历史正文', async ({page}) => {
  const createdAt = '2026-12-15T10:00:00Z'
  const ticket = {
    id: 'check', subject: '新建咨询', status: 'waiting_staff', revision: 1,
    createdAt, updatedAt: createdAt, resourceType: 'order', resourceId: 'mine',
  }
  const detail = {ticket, messages: [{revision: 1, staff: false, body: '待核查事项', kind: 'created', createdAt}]}
  let blocked = false
  const requests: TicketInput[] = []
  await page.route('/api/**', route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    const json = (data: unknown, status = 200) => route.fulfill({json: data, status})
    if (path === '/api/setup') return json({initialized: true, database: 'sqlite'})
    if (path === '/api/site') return json({siteName: 'SubKite', registrationEnabled: true})
    if (path === '/api/me') return json({id: 'first', role: 'user', email: 'test@example.test'})
    if (path === '/api/notifications/unread') return json({unreadCount: 0})
    if (path === '/api/orders') return json([{kind: 'purchase', id: 'mine', planName: '测试套餐'}])
    if (path === '/api/tickets') {
      if (request.method() === 'POST') {
        requests.push(request.postDataJSON())
        return requests.length === 1 ? json({code: 'ticket_conflict', message: '请求冲突'}, 409) : json(detail)
      }
      return json({items: [{...ticket, id: 'earlier', subject: '核对先前提交'}], waitingCount: 0, nextBefore: ''})
    }
    if (path === '/api/tickets/check') {
      return blocked ? json({code: 'forbidden', message: '禁止访问'}, 403) : json(detail)
    }
    return json([])
  })
  await page.goto('/tickets#order-other')
  await expect(page.getByRole('alert')).toContainText('找不到该项目')
  const submit = button(page, '提交工单')
  await expect(submit).toBeDisabled()
  await page.getByRole('combobox', {name: '关联项目'}).selectOption('order-mine')
  await page.getByRole('textbox', {name: '工单主题'}).fill(ticket.subject)
  const body = page.getByRole('textbox', {name: '问题描述'})
  await body.fill('待核查事项')
  await submit.click()
  await expect(page.getByText(/核对先前提交/)).toBeVisible()
  await expect(body).toHaveValue('待核查事项')
  await submit.click()
  await expect(page.getByText('待核查事项')).toBeVisible()
  expect(requests[1].requestId).not.toBe(requests[0].requestId)
  expect(requests[1]).toMatchObject({resourceType: 'order', resourceId: 'mine'})
  blocked = true
  await button(page, '刷新').click()
  await expect(page.getByRole('alert')).toContainText('无权访问')
  await expect(page.getByText('待核查事项')).toHaveCount(0)
  await expect(page.getByRole('textbox', {name: '回复内容'})).toHaveCount(0)
})
