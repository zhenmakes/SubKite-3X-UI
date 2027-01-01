// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { statusText } from './domain'

type NoticeText = {
  title: string
  detail: string
  resource: 'order' | 'subscription' | 'security' | 'ticket' | null
  tone: 'normal' | 'attention' | 'success'
}

function expiry(days: number): NoticeText {
  return {
    title: '订阅将在 ' + days + ' 天内到期', detail: '请查看到期时间。如需继续使用，可在到期前续费。',
    resource: 'subscription', tone: 'attention',
  }
}

function usage(percent: number): NoticeText {
  return {
    title: '流量使用已达 ' + percent + '%', detail: '请查看本期剩余流量，按需加购流量包。',
    resource: 'subscription', tone: 'attention',
  }
}

const messages: Record<string, NoticeText> = {
  'subscription.expiry_7': expiry(7),
  'subscription.expiry_3': expiry(3),
  'subscription.expiry_1': expiry(1),
  'subscription.usage_80': usage(80),
  'subscription.usage_90': usage(90),
  'ticket.replied': {
    title: '客服已回复工单', detail: '请查看回复，并按需补充信息。', resource: 'ticket', tone: 'normal',
  },
  'ticket.closed': {
    title: '工单已关闭', detail: '可在工单中查看完整沟通记录和处理结果。', resource: 'ticket', tone: 'normal',
  },
  'account.password': {
    title: '登录密码已修改', detail: '其他会话已退出。如有疑问，请检查登录设备并联系管理员。', resource: 'security', tone: 'normal',
  },
  'order.granted': {
    title: '管理员已赠送权益', detail: '本次赠送免费，可在订单详情中查看交付进度。', resource: 'order', tone: 'success',
  },
  'order.compensated': {
    title: '订单已补偿', detail: '请在订单售后查看补偿内容与处理进度。', resource: 'order', tone: 'success',
  },
  'refund.requested': {
    title: '退款申请待审核', detail: '本单交付与服务已暂停，可在订单售后查看审核进度。', resource: 'order', tone: 'normal',
  },
  'refund.rejected': {
    title: '退款申请已驳回', detail: '本次退款冻结已解除。如有疑问，请提交工单。', resource: 'order', tone: 'attention',
  },
  'refund.refunded': {
    title: '已全额退款', detail: '可在订单售后查看退款金额与权限回收进度。沙箱退款不涉及真实资金。', resource: 'order', tone: 'success',
  },
  'refund.failed': {
    title: '退款失败', detail: '本次退款冻结已解除，请提交工单联系管理员处理。', resource: 'order', tone: 'attention',
  },
  'payment.applied': {
    title: '付款已入账', detail: '请在订单详情中查看支付环境和交付进度。', resource: 'order', tone: 'success',
  },
  'payment.review': {
    title: '付款待核对', detail: '请保留订单号，联系管理员核对付款情况。', resource: 'order', tone: 'attention',
  },
  'payment.returned': {
    title: '异常款项已登记退回', detail: '一笔未入账的款项已完成核对。退回登记不影响已交付权益，沙箱和历史模拟记录不涉及实际资金。', resource: 'order', tone: 'normal',
  },
  'delivery.partial': {
    title: '订单' + statusText.partial, detail: '线路尚未全部就绪，可在订单详情中查看进度。', resource: 'order', tone: 'attention',
  },
  'delivery.delivered': {
    title: '订单已交付', detail: '可在「我的订阅」查看权益和获取订阅链接。', resource: 'order', tone: 'success',
  },
  'delivery.failed': {
    title: '订单交付失败', detail: '请保留订单号，联系管理员处理。', resource: 'order', tone: 'attention',
  },
  'subscription.pause': {
    title: '订阅已暂停', detail: '暂停期间有效期继续计算，请联系管理员确认。', resource: 'subscription', tone: 'attention',
  },
  'subscription.exhausted': {
    title: '订阅流量已用尽', detail: '套餐在售且订阅仍有效时，可加购流量。按月重置的套餐续费不会提前刷新额度。',
    resource: 'subscription', tone: 'attention',
  },
  'subscription.resume': {
    title: '订阅已恢复', detail: '可前往订阅页面查看剩余流量和有效期。', resource: 'subscription', tone: 'success',
  },
  'subscription.link': {
    title: '订阅链接已签发', detail: '如果不是你本人操作，请立即撤销订阅链接并检查账户安全。', resource: 'subscription', tone: 'normal',
  },
  'subscription.link_revoked': {
    title: '订阅链接已撤销', detail: '原链接已失效，订阅权益保留，未生成新链接。', resource: 'subscription', tone: 'normal',
  },
}

export function notificationText(kind: string): NoticeText {
  return Object.hasOwn(messages, kind) ? messages[kind] : {
    title: '账户动态', detail: '账户信息有更新。', resource: null, tone: 'normal',
  }
}
