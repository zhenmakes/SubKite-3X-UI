// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import type { AuditEntry, AuditSearchInput } from './api/client'
import { statusText } from './domain'
import { syncResult } from './inventory'

export const actionNames: Record<string, string> = {
  'order.granted': '赠送权益', 'order.xui_approved': '批准测试交付',
  'order.xui_auto': '绑定 3X-UI 自动交付',
  'refund.requested': '申请退款', 'refund.approved': '批准退款', 'refund.rejected': '驳回退款',
  'refund.refunded': '全额退款成功', 'refund.failed': '退款失败', 'refund.check': '重查退款',
  'refund.attention': '退款待人工核实', 'order.compensated': '安排订单补偿', 'order.compensation_applied': '订单补偿生效',
  'payment.checking': '开始付款核对', 'payment.returned': '登记异常款项已退回',
  'payment.alipay_settings': '修改支付宝渠道配置', 'payment.alipay_checkout': '发起支付宝支付',
  'payment.stripe_settings': '修改 Stripe 渠道配置', 'payment.stripe_checkout': '发起 Stripe 支付',
  'payment.epusdt_settings': '修改 EPUSDT 渠道配置', 'payment.epusdt_checkout': '发起 EPUSDT 支付',
  'usage.accepted': '计入模拟用量', 'usage.regression': '用量计数回退',
  'ticket.created': '新建工单', 'ticket.replied': '回复工单', 'ticket.closed': '关闭工单',
  'account.password': '修改登录密码', 'session.revoke': '退出指定会话', 'session.revoke_others': '退出其他会话',
  'line.created': '新建线路', 'line.updated': '修改线路', 'line.removed': '移除线路',
  'panel.created': '添加面板', 'panel.updated': '修改面板', 'panel.removed': '移除面板', 'panel.checked': '测试面板连接',
  'panel.synced': '同步面板资源', 'settings.updated': '修改系统设置',
  'mail.test': '发送测试邮件', 'mail.template': '修改邮件模板', 'account.password_reset': '通过邮箱重置密码',
  'account.email_verified': '验证账号邮箱', 'notification.preferences': '修改通知偏好',
  'admin.created': '创建管理员',
  'user.disabled': '禁用用户', 'user.enabled': '启用用户',
  'user.support_granted': '授予客服权限', 'user.support_revoked': '撤销客服权限',
  'plan.created': '新建套餐', 'plan.updated': '修改套餐', 'plan.published': '上架套餐', 'plan.unpublished': '下架套餐',
  'subscription.pause': '暂停订阅', 'subscription.resume': '恢复订阅', 'subscription.link_issued': '签发订阅链接',
  'subscription.link_revoked': '撤销订阅链接', 'subscription.quota_reset': '按月重置流量',
  'delivery.partial': statusText.partial, 'delivery.failed': '交付失败', 'delivery.delivered': '完成交付', 'delivery.retry': '重新交付',
  'order.created': '创建订单', 'order.cancelled': '取消订单', 'payment.review': '收款待核对', 'payment.applied': '付款入账',
}

export function auditAction(entry: AuditEntry) {
  if (entry.action === 'usage.regression') return entry.actor ? '模拟计数回退' : '主控计数回退'
  return actionNames[entry.action] ?? entry.action
}

export function auditDetail(entry: AuditEntry) {
  if (entry.action === 'payment.alipay_checkout') return entry.detail === 'live' ? '支付宝正式支付' : '支付宝沙箱支付'
  if (entry.action === 'payment.stripe_checkout') return entry.detail === 'live' ? 'Stripe 正式支付' : 'Stripe 托管收银台 · 沙箱测试'
  if (entry.action === 'payment.epusdt_checkout') return 'EPUSDT 正式支付 · USDT (TRC20)'
  if (entry.action === 'usage.regression' && !entry.actor && entry.detail === 'xui') return '主控汇总用量低于上次可信读数'
  if (entry.action === 'panel.synced') return syncResult(entry.detail)
  if (entry.action === 'admin.created' && entry.detail === 'web') return '网页安装向导'
  if (entry.action === 'admin.created' && entry.detail === 'cli') return '命令行'
  if (entry.action.startsWith('ticket.')) return entry.detail === 'staff' ? '客服操作' : '用户操作'
  return entry.detail || '—'
}

export const emptyFilters = {query: '', action: '', subject: '', start: '', end: ''}
export type AuditFilters = typeof emptyFilters

// Use local calendar days, including when clocks change during a date range.
function boundary(value: string, nextDay: boolean) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return
  const date = new Date(value + 'T00:00:00')
  if (date.getDate() !== Number(value.slice(-2))) return
  if (nextDay) date.setDate(date.getDate() + 1)
  if (date.getUTCFullYear() > 9999 || date.getUTCFullYear() < 1) return
  return date.toISOString()
}

export function auditInput(filters: AuditFilters, before?: string): {body?: AuditSearchInput; error?: string} {
  const query = filters.query.trim()
  const subject = filters.subject.trim()
  const {action, start, end} = filters
  if ([...query].length > 128) return {error: '关键词不能超过 128 字。'}
  if ([...subject].length > 128) return {error: '对象编号不能超过 128 字。'}
  const from = start && boundary(start, false)
  const until = end && boundary(end, true)
  if ((start && !from) || (end && !until)) return {error: '请输入有效的日期。'}
  if (start && end && start > end) return {error: '结束日期不能早于开始日期。'}
  const body: AuditSearchInput = {}
  if (query) body.query = query
  if (subject) body.subject = subject
  if (action) body.action = action
  if (from) body.from = from
  if (until) body.until = until
  if (before) body.before = before
  return {body}
}
