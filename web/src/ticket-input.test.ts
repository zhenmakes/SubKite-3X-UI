// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { describe, expect, it } from 'vitest'
import { notificationText } from './notification-text'
import { ticketAttempt, ticketBody, ticketLocation, ticketSubject } from './ticket-input'

describe('工单输入', () => {
  it('按 Unicode 字符计数，清除首尾空白，仅正文允许换行', () => {
    expect(ticketSubject.parse('  咨询  ')).toBe('咨询')
    expect(ticketBody.parse('  第一行\n第二行  ')).toBe('第一行\n第二行')
    expect(ticketSubject.safeParse('第一行\n第二行').success).toBe(false)
    for (const [schema, limit] of [[ticketSubject, 80], [ticketBody, 2000]] as const) {
      expect(schema.safeParse('🪁'.repeat(limit)).success).toBe(true)
      for (const invalid of [' ', ' 字 ', '🪁'.repeat(limit + 1), '不可见\u200b字符', '含\t制表符']) {
        expect(schema.safeParse(invalid).success).toBe(false)
      }
    }
  })

  it('在发出请求前拦截常见凭据和订阅链接，也允许一般问题', () => {
    for (const text of ['https://example.test/sub/example', 'TOKEN=example', '密码：example', 'Bearer example', 'ss://example']) {
      for (const schema of [ticketSubject, ticketBody]) {
        expect(schema.safeParse(text).success).toBe(false)
        expect(schema.safeParse(encodeURIComponent(text)).success).toBe(false)
      }
    }
    expect(ticketBody.safeParse('使用量 95% 时如何重置密码？').success).toBe(true)
  })

  it('相同请求重用随机编号，修改正文、关闭选项或消息版本后重新生成', () => {
    const reply = {body: '请协助', close: false, revision: 2}
    const previous = ticketAttempt(reply)
    expect(ticketAttempt({...reply}, previous).requestId).toBe(previous.requestId)
    expect(previous.requestId).toMatch(/^[\x21-\x7e]{8,128}$/)
    for (const change of [{body: '已解决'}, {close: true}, {revision: 3}]) {
      expect(ticketAttempt({...reply, ...change}, previous).requestId).not.toBe(previous.requestId)
    }
    const create = {body: '咨询', subject: '帮助', resourceType: 'order', resourceId: 'a'}
    const created = ticketAttempt(create)
    expect(ticketAttempt(create, created)).toEqual(created)
    expect(ticketAttempt({...create, resourceId: 'b'}, created).requestId).not.toBe(created.requestId)
  })

  it('通知打开工单，订单或订阅入口预选关联项目，拒绝异常路径', () => {
    for (const kind of ['ticket.replied', 'ticket.closed']) expect(notificationText(kind).resource).toBe('ticket')
    expect(ticketLocation('ticket-test-01')).toEqual({view: 'detail', id: 'test-01'})
    for (const selection of ['order-123', 'subscription-test_01']) {
      expect(ticketLocation(selection)).toEqual({view: 'new', selection})
    }
    for (const value of ['ticket-', 'ticket-../admin', 'ticket-abc%3f', 'other-x']) {
      expect(ticketLocation(value)).toEqual({view: 'list'})
    }
  })
})
