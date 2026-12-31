// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import type { UseFormRegisterReturn } from 'react-hook-form'

type Props = {
  saved: {sandbox?: boolean; enabled: boolean}
  sandbox: boolean
  onSwitch?: (sandbox: boolean) => void
  enable: UseFormRegisterReturn<'enabled'>
  confirm: UseFormRegisterReturn<'confirmLive'>
  needsConfirmation: boolean
  error?: string
  disabled: boolean
}

export function PaymentEnvironment({saved, sandbox, onSwitch, enable, confirm, needsConfirmation, error, disabled}: Props) {
  const savedSandbox = onSwitch ? saved.sandbox ?? true : false
  return <fieldset className="surface payment-environment" disabled={disabled} aria-label="渠道与环境">
    <div className="payment-controls">
      <div className="flex items-center gap-2">
        <h2 className="text-sm">已保存配置</h2>
        <span className={'status ' + (saved.enabled ? savedSandbox ? 'working' : 'attention' : 'off')}>
          <i/>{savedSandbox ? '沙箱' : '生产'} · {saved.enabled ? '已启用' : '已停用'}
        </span>
      </div>
      <label className="settings-switch">启用渠道
        <input role="switch" type="checkbox" {...enable}/>
      </label>
      {onSwitch && <label className="settings-switch">使用沙箱
        <input role="switch" type="checkbox" checked={sandbox} aria-describedby="payment-mode-help"
          onChange={e => onSwitch(e.target.checked)}/>
      </label>}
    </div>
    <p id="payment-mode-help" aria-live="polite">
      {sandbox ? '正在编辑沙箱配置。沙箱付款仅用于测试，请勿上传生产密钥。'
        : <><strong>正在编辑生产配置。</strong>启用后将真实收款，需公网 HTTPS。请先核对套餐交付方式，自动交付订单会写入 3X-UI 主控。</>}
      {onSwitch ? '切换会清空未保存的输入，保存后生效。' : '此渠道仅支持正式支付。'}
    </p>
    {needsConfirmation && <div className="field">
      <label className="clear-password">
        <input type="checkbox" {...confirm} aria-invalid={!!error}/>
        我已核对生产配置，确认启用真实收款
      </label>
      {error && <small role="alert">{error}</small>}
    </div>}
  </fieldset>
}
