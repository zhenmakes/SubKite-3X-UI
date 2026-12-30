// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import type { AdminLine, Panel, PanelInventory, PanelNode } from './api/client'

const syncLabels: Record<string, string> = {
  ready: '同步成功', denied: '认证失败', timeout: '连接超时', tls: '证书校验失败',
  blocked: '地址受限', unreachable: '无法连接', invalid: '响应格式不符', key_error: '凭据无法解密',
}

export function syncResult(code: string) {
  return Object.hasOwn(syncLabels, code) ? syncLabels[code] : '同步结果未知'
}

export function panelAvailable(panel: Panel) {
  const summary = panel.inventory
  return panel.enabled && (!summary || (summary.status === 'ready' && !!summary.syncedAt))
}

export function nodeName(node: PanelNode) {
  return node.name.trim() || '节点 #' + node.id
}

export function nodeStatus(node: PanelNode) {
  if (!node.enabled) return '已停用'
  if (node.status === 'online') return '在线'
  if (node.status === 'offline') return '离线'
  return '状态未知'
}

export function inventoryRows(inventory: PanelInventory, lines: AdminLine[] = [], saved?: AdminLine) {
  const nodes = new Map(inventory.nodes.map(node => [node.id, node]))
  const occupied = new Map(lines.filter(line => line.panelId === inventory.panelId && line.code !== saved?.code)
    .map(line => [line.inboundId, line.name]))
  return inventory.inbounds.map(item => {
    const node = item.nodeId > 0 ? nodes.get(item.nodeId) : undefined
    const location = !item.nodeId ? '主控本机' : !node ? '节点未识别' : nodeName(node)
    const status = node && nodeStatus(node)
    const reason = occupied.has(item.id) ? '已占用 · ' + occupied.get(item.id)
      : !item.enabled ? '入站已停用'
      : item.nodeId !== 0 && !node ? '节点未识别'
      : node && !node.enabled ? '节点已停用'
      : !item.selectable ? '不可关联' : ''
    const name = '#' + item.id + (item.remark ? ' ' + item.remark : '')
    const source = location + (status ? '（' + status + '）' : '')
    const endpoint = (item.protocol || '协议未知') + ' · ' + item.port
    const label = [name, source, endpoint, reason === location ? '' : reason].filter(Boolean).join(' · ')
    return {id: item.id, nodeId: item.nodeId, name, source, endpoint, reason, label}
  })
}

export function filterInventory(inventory: PanelInventory, search: string, lines: AdminLine[] = []) {
  const text = search.trim().toLowerCase()
  const matches = (value: string) => value.toLowerCase().includes(text)
  const nodes = inventory.nodes.filter(node =>
    matches('#' + node.id + ' ' + nodeName(node) + ' ' + nodeStatus(node)))
  const matchingNodes = new Set(nodes.map(node => node.id))
  const inbounds = inventoryRows(inventory, lines).filter(row => matches(row.label) || matchingNodes.has(row.nodeId))
  return {nodes, inbounds}
}

type Mapping = {
  panelId: string
  inboundId: number
  selectedRevision?: number
  panel?: Panel
  inventory?: PanelInventory
  saved?: AdminLine
  lines: AdminLine[]
}

// A failed refresh cannot replace the revision the operator selected. An
// unchanged mapping, however, needs no access to the panel or its snapshot.
export function mappingRevision(input: Mapping): {blocked?: boolean; panelRevision?: number} {
  const {panelId, inboundId, selectedRevision, panel, inventory, saved, lines} = input
  if (!panelId || (saved?.panelId === panelId && saved.inboundId === inboundId)) return {}
  if (!panel || panel.id !== panelId || !panelAvailable(panel)) return {blocked: true}
  if (!panel.inventory) return selectedRevision === undefined ? {} : {blocked: true}
  if (!inventory || inventory.panelId !== panelId || inventory.revision !== panel.revision ||
      inventory.revision !== selectedRevision) return {blocked: true}
  const option = inventoryRows(inventory, lines, saved).find(row => row.id === inboundId)
  return option && !option.reason ? {panelRevision: inventory.revision} : {blocked: true}
}
