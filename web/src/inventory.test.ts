// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { describe, expect, it } from 'vitest'
import type { AdminLine, Panel, PanelInventory } from './api/client'
import { auditDetail } from './audit-input'
import { filterInventory, inventoryRows, mappingRevision, nodeName, panelAvailable } from './inventory'

const time = '2026-12-01T15:04:05Z'
const panel: Panel = {
  id: 'main', revision: 6, name: '演示主控', origin: 'https://example.test', hasBasePath: false, enabled: true,
  checkedAt: '', latencyMs: 0, checkStatus: 'unchecked',
  inventory: {attemptedAt: time, syncedAt: time, status: 'ready', nodeCount: 3, inboundCount: 8},
}
const inbound = {enabled: true, selectable: true, protocol: 'vless', port: 443, remark: ''}
const inventory: PanelInventory = {
  panelId: panel.id, revision: panel.revision,
  nodes: [
    {id: 1, enabled: true, status: 'offline', name: '演示节点'},
    {id: 2, enabled: true, status: 'unknown', name: ''},
    {id: 3, enabled: false, status: 'online', name: '停用节点'},
  ],
  inbounds: [
    {...inbound, id: 10, nodeId: 0, remark: '本地入口'},
    {...inbound, id: 11, nodeId: 1, port: 8143},
    {...inbound, id: 12, nodeId: 2},
    {...inbound, id: 13, nodeId: 3},
    {...inbound, id: 14, nodeId: 0, enabled: false},
    {...inbound, id: 15, nodeId: 1, selectable: false},
    {...inbound, id: 16, nodeId: -1},
    {...inbound, id: 17, nodeId: 99},
  ],
}
const saved: AdminLine = {
  code: 'LOCAL', name: '当前线路', panelId: panel.id, panelName: panel.name, inboundId: 10,
  enabled: true, revision: 5, planCount: 0, activePlanCount: 0,
}
const binding = {
  panelId: panel.id, inboundId: 11, panel, inventory, selectedRevision: inventory.revision, lines: [saved],
}
const failure: Panel = {...panel, inventory: {...panel.inventory!, status: 'timeout'}}
const disabled = {...panel, enabled: false}

describe('面板本地资源', () => {
  it('区分本机、离线、状态未知及来源不明，空名称回退到编号', () => {
    const rows = inventoryRows(inventory)
    expect(rows[0]).toMatchObject({source: '主控本机', reason: ''})
    expect(rows[1]).toMatchObject({source: '演示节点（离线）', reason: ''})
    expect(rows[2]).toMatchObject({source: '节点 #2（状态未知）', reason: ''})
    expect(nodeName(inventory.nodes[1])).toBe('节点 #2')
    expect(rows.slice(3).map(item => item.reason)).toEqual([
      '节点已停用', '入站已停用', '不可关联', '节点未识别', '节点未识别',
    ])
  })

  it('按节点名、备注、入站编号、端口和协议筛选，保留匹配节点下的入站', () => {
    const result = filterInventory(inventory, ' 演示 ')
    expect(result.nodes.map(item => item.id)).toEqual([1])
    expect(result.inbounds.map(item => item.id)).toEqual([11, 15])
    for (const text of ['#11', '8143']) expect(filterInventory(inventory, text).inbounds.map(item => item.id)).toEqual([11])
    expect(filterInventory(inventory, '本地入口').inbounds.map(item => item.id)).toEqual([10])
    expect(filterInventory(inventory, 'VLESS').inbounds).toHaveLength(8)
    expect(filterInventory(inventory, '无匹配')).toEqual({nodes: [], inbounds: []})
  })

  it('按主控与线路区分占用，自己的原入站可保留', () => {
    expect(filterInventory(inventory, saved.name, [saved]).inbounds.map(row => row.id)).toEqual([10])
    expect(inventoryRows(inventory, [saved])[0].reason).toContain('已占用')
    expect(inventoryRows(inventory, [saved], saved)[0].reason).toBe('')
    expect(inventoryRows(inventory, [{...saved, panelId: 'other'}])[0].reason).toBe('')
    expect(mappingRevision({...binding, inboundId: 10})).toEqual({blocked: true})
    expect(mappingRevision({...binding, inboundId: 10, saved})).toEqual({})
  })

  it('提交所选快照版本，拒绝跨主控、旧选择、未加载、停用和无法识别的入站', () => {
    expect(mappingRevision(binding)).toEqual({panelRevision: 6})
    expect(mappingRevision({...binding, saved})).toEqual({panelRevision: 6})
    for (const change of [
      {inventory: undefined}, {panel: undefined}, {panelId: 'other'}, {selectedRevision: 5},
      {inventory: {...inventory, panelId: 'other'}}, {inventory: {...inventory, revision: 5}},
      {panel: {...panel, revision: 7}}, {selectedRevision: undefined},
      ...[13, 14, 15, 16, 17, 98].map(inboundId => ({inboundId})),
    ]) expect(mappingRevision({...binding, ...change})).toEqual({blocked: true})
  })

  it('失败或停用时允许原关联和解绑，未同步时兼容手填', () => {
    for (const target of [failure, disabled, {...failure, inventory: {...failure.inventory!, syncedAt: ''}}]) {
      expect(panelAvailable(target)).toBe(false)
      const old = {...binding, panel: target, saved, inventory: undefined}
      expect(mappingRevision(old)).toEqual({blocked: true})
      expect(mappingRevision({...old, inboundId: 10})).toEqual({})
      expect(mappingRevision({...old, panelId: '', inboundId: 0})).toEqual({})
    }
    const manual = {...binding, panel: {...panel, inventory: undefined}, inventory: undefined}
    expect(mappingRevision(manual)).toEqual({blocked: true})
    expect(mappingRevision({...manual, selectedRevision: undefined})).toEqual({})
  })

  it('仅翻译已知的资源同步审计状态，未知内容不回显', () => {
    const entry = {id: '1', action: 'panel.synced', actor: '', subject: panel.id, createdAt: time}
    const labels = {ready: '同步成功', denied: '认证失败', timeout: '连接超时', tls: '证书校验失败',
      blocked: '地址受限', unreachable: '无法连接', invalid: '响应格式不符', key_error: '凭据无法解密'}
    for (const [detail, label] of Object.entries(labels)) expect(auditDetail({...entry, detail})).toBe(label)
    for (const detail of ['constructor', '__proto__', '未识别内容']) {
      expect(auditDetail({...entry, detail})).toBe('同步结果未知')
    }
  })
})
