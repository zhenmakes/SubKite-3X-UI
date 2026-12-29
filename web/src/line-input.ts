// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { z } from 'zod'
import type { AdminLine, LineInput } from './api/client'
import { reasonInput } from './plan-input'

export function lineInput(lines: AdminLine[], saved?: AdminLine) {
  return z.object({
    code: z.string().trim()
      .regex(/^[A-Z][A-Z0-9_-]{1,23}$/, '代码须以大写字母开头，共 2 至 24 位，可用大写字母、数字、短横线和下划线')
      .refine(value => !['ALL', 'DIRECT', 'PROXY', 'REJECT'].includes(value), '该代码由系统保留，请换一个代码')
      .refine(value => saved ? value === saved.code : !lines.some(line => line.code === value), '线路代码已存在或不可更改'),
    name: z.string().trim()
      .refine(name => !!name && [...name].length <= 48 && !/\p{Cc}/u.test(name), '请输入 1 至 48 字的线路名称')
      .refine(name => !lines.some(line => line.code !== saved?.code && line.name === name), '线路名称已存在'),
    enabled: z.boolean(),
    panelId: z.string(),
    inboundId: z.string().trim(),
    reason: reasonInput,
  }).superRefine(({panelId, inboundId}, ctx) => {
    if (panelId && (!/^[1-9]\d{0,9}$/.test(inboundId) || Number(inboundId) > 2147483647)) {
      ctx.addIssue({code: 'custom', path: ['inboundId'], message: '请输入 1 至 2147483647 的整数'})
    } else if (panelId && lines.some(line => line.code !== saved?.code &&
        line.panelId === panelId && line.inboundId === Number(inboundId))) {
      ctx.addIssue({code: 'custom', path: ['inboundId'], message: '此主控的入站已关联其他线路'})
    }
  }).transform((values): LineInput => ({
    ...values, revision: saved?.revision ?? 0, inboundId: values.panelId ? Number(values.inboundId) : 0,
  }))
}
