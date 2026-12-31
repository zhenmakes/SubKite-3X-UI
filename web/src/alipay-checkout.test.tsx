// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it, vi } from 'vitest'
import { PaymentOptions, ScanCheckout } from './alipay-checkout'
import { PaymentCheckWait } from './api/customer'

describe('沙箱收银台', () => {
  it('三个入口均为主动操作，提交期间禁止重复发起', () => {
    const select = vi.fn()
    const html = renderToStaticMarkup(<PaymentOptions pending="qr" select={select}/>)
    expect(html.match(/<button[^>]*disabled/g)).toHaveLength(3)
    for (const label of ['电脑网站支付', '手机网站支付', '扫码支付']) expect(html).toContain(label)
    expect(select).not.toHaveBeenCalled()
  })

  it('仅在本地绘制图形，查单等待时保留二维码且不暴露原文或跳转链接', () => {
    const order = {planName: '测试套餐', amountMinor: '1250', currency: 'CNY'}
    const payment = {qrCode: 'https://example.test/synthetic-secret', expiresAt: Date.parse('2030-01-01T00:05:00Z')}
    const html = renderToStaticMarkup(<ScanCheckout order={order} payment={payment}
      checking={false} error={new PaymentCheckWait('请等待 5 秒再查询')} check={vi.fn()} close={vi.fn()}/>)
    expect(html).toContain('支付宝沙箱支付二维码')
    expect(html).toContain('<path')
    expect(html).toContain('¥12.50')
    expect(html).toContain('请等待 5 秒再查询')
    expect(html).not.toMatch(/synthetic-secret|href=|src=|role="alert"/)
  })
})
