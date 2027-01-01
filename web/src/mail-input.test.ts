// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { expect, it } from 'vitest'
import { mailInput, mailResult } from './mail-input'
import { resetPassword } from './credentials'

it('验证邮件模板的字数、内容、占位符与操作原因', () => {
  const input = {subject: '{{site}} 验证码', body: '请在 10 分钟内输入 {{code}}。', reason: '调整文案'}
  for (const kind of ['register', 'reset', 'verify'] as const) {
    const schema = mailInput(kind)
    expect(schema.parse(input)).toEqual(input)
    for (const change of [{subject: '{{code}}'}, {subject: 'test\nx'}, {body: '{{site}}'}, {subject: '字'.repeat(121)},
      {body: '{{code}}' + '字'.repeat(1993)}, {body: '{{code}} {link}'}, {body: '{{code}} {{unknown}}'}, {reason: ''}]) {
      expect(schema.safeParse({...input, ...change}).success).toBe(false)
    }
  }
  expect(mailInput('test').safeParse(input).success).toBe(false)
  expect(mailInput('test').safeParse({...input, body: '{{site}} 发送成功。'}).success).toBe(true)
  for (const kind of ['expiry', 'usage', 'ticket', 'payment', 'delivery'] as const) {
    const schema = mailInput(kind)
    const reminder = {subject: '{{site}} 提醒', body: '您好，{{detail}}', reason: '更新提醒'}
    expect(schema.parse(reminder)).toEqual(reminder)
    for (const invalid of [{subject: '{{detail}}'}, {body: '{{code}}'}, {body: '{{site}}'}, {body: '{{detail}} {{code}}'}]) {
      expect(schema.safeParse({...reminder, ...invalid}).success).toBe(false)
    }
    expect(mailInput('verify').safeParse(reminder).success).toBe(false)
    expect(mailInput('test').safeParse(reminder).success).toBe(false)
  }
})

it('区分等待发送和等待重试，隐藏未识别的故障详情', () => {
  const item = {id: '1', kind: 'reset', recipient: 'a***@example.test', status: 'pending',
    attempts: 0, errorCode: '', createdAt: '', updatedAt: ''} as const
  expect(mailResult(item).label).toBe('待发送')
  expect(mailResult({...item, attempts: 1, errorCode: 'smtp_timeout'})).toMatchObject({
    label: '等待重试', detail: '邮件服务响应超时',
  })
  expect(mailResult({...item, status: 'failed', errorCode: 'private'}).detail).toBe('发送状态异常')
})

it('重置密码保留前导零，并校验验证码与确认密码', () => {
  const input = {email: 'user@example.test', code: '012345', password: 'example-secret', confirmPassword: 'example-secret'}
  expect(resetPassword.parse(input)).toEqual(input)
  for (const change of [{code: '01234'}, {code: '0123456'}, {code: '12345a'}, {code: ' 12345'}, {confirmPassword: 'changed'}]) {
    expect(resetPassword.safeParse({...input, ...change}).success).toBe(false)
  }
})
