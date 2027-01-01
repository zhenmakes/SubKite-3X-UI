// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package settings validates site preferences and prepares versioned updates.
package settings

import (
	"errors"
	"net/mail"
	"net/netip"
	"net/url"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/store"
)

var ErrConflict = errors.New("settings: stale revision")

// Invalid contains a displayable explanation, never the submitted values.
type Invalid string

func (e Invalid) Error() string { return string(e) }

func validText(s string, limit int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit && strings.IndexFunc(s, unicode.IsControl) < 0
}

func validLogo(raw string) bool {
	if raw == "" {
		return true
	}
	if !validText(raw, 1024) || strings.ContainsAny(raw, "\\#") || strings.IndexFunc(raw, unicode.IsSpace) >= 0 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Opaque != "" {
		return false
	}
	if strings.HasPrefix(raw, "/") {
		// Never load the site's API, subscription tokens, or protocol-relative URLs as an image.
		p := path.Clean(u.Path)
		return !strings.HasPrefix(raw, "//") && !strings.HasPrefix(u.Path, "//") && !strings.Contains(u.Path, "\\") &&
			p != "/api" && p != "/sub" && !strings.HasPrefix(p, "/api/") && !strings.HasPrefix(p, "/sub/")
	}
	if u.Scheme != "https" || u.Hostname() == "" || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if p := u.Port(); p != "" {
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	return true
}

func validHost(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == ""
	}
	for _, part := range strings.Split(host, ".") {
		if len(part) == 0 || len(part) > 63 || part[0] == '-' || part[len(part)-1] == '-' {
			return false
		}
		for _, c := range part {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

func validSender(value string) bool {
	if !validText(value, 254) || len(value) > 254 || strings.LastIndexByte(value, '@') > 64 {
		return false
	}
	addr, err := mail.ParseAddress(value)
	return err == nil && addr.Address == value && addr.Name == ""
}

func Prepare(body contract.UpdateSettingsRequest, old store.SiteSetting, key []byte) (store.SaveSettingsParams, error) {
	var out store.SaveSettingsParams
	m := body.SMTP
	if body.Revision < 1 || body.LogoURL == nil || body.RegistrationEnabled == nil || m.Enabled == nil || m.Host == nil || m.Username == nil || m.FromAddress == nil {
		return out, Invalid("请提交完整的系统设置")
	}
	if body.Revision != int(old.Revision) {
		return out, ErrConflict
	}
	name, logo := strings.TrimSpace(body.SiteName), strings.TrimSpace(*body.LogoURL)
	if name == "" || !validText(name, 48) {
		return out, Invalid("站点名称需要 1 至 48 个字符")
	}
	if !validLogo(logo) {
		return out, Invalid("Logo 请使用 HTTPS 图片地址或以 / 开头的站内图片路径")
	}
	if m.Port < 1 || m.Port > 65535 || !m.TLSMode.Valid() {
		return out, Invalid("请检查 SMTP 端口和加密模式")
	}
	host := strings.ToLower(strings.TrimSpace(*m.Host))
	user, sender := strings.TrimSpace(*m.Username), strings.TrimSpace(*m.FromAddress)
	if (*m.Enabled || host != "") && !validHost(host) {
		return out, Invalid("请填写有效的 SMTP 主机名或 IP 地址，不含协议和端口")
	}
	if (*m.Enabled || sender != "") && !validSender(sender) {
		return out, Invalid("请填写有效的发件邮箱")
	}
	if !validText(user, 254) {
		return out, Invalid("请检查 SMTP 用户名")
	}
	out = store.SaveSettingsParams{
		SiteName: name, LogoUrl: logo, RegistrationEnabled: *body.RegistrationEnabled, Revision: old.Revision,
		VerifyRegistration: old.VerifyRegistration, PasswordRecovery: old.PasswordRecovery,
		OrderingPaused: old.OrderingPaused,
		SmtpEnabled:    *m.Enabled, SmtpHost: host, SmtpPort: int32(m.Port), SmtpTlsMode: string(m.TLSMode),
		SmtpUsername: user, SmtpFromAddress: sender,
	}
	// Older clients omit this field. Only an explicit false may reopen sales.
	if body.OrderingPaused != nil {
		out.OrderingPaused = *body.OrderingPaused
	}
	if body.VerifyRegistration != nil {
		out.VerifyRegistration = *body.VerifyRegistration
	}
	if body.PasswordRecovery != nil {
		out.PasswordRecovery = *body.PasswordRecovery
	}
	if !out.SmtpEnabled && (out.VerifyRegistration || out.PasswordRecovery) {
		return out, Invalid("注册邮箱验证和密码找回需要启用 SMTP。停用邮件前请先关闭这两项功能")
	}
	var password string
	if m.Password != nil {
		password = *m.Password
	}
	clearPassword := m.ClearPassword != nil && *m.ClearPassword
	switch {
	case password != "":
		if clearPassword {
			return out, Invalid("不能同时清除和更新 SMTP 密码")
		}
		if !validText(password, 1024) {
			return out, Invalid("SMTP 密码最多 1024 个字符，不能包含控制字符")
		}
		if host == "" || user == "" {
			return out, Invalid("设置密码时需同时填写 SMTP 主机和用户名")
		}
		if strings.Contains(body.Reason, password) {
			return out, Invalid("操作原因中请勿填写 SMTP 密码")
		}
		encrypted, err := sealPassword(key, out, password)
		if err != nil {
			return out, err
		}
		out.SmtpPassword = encrypted
	case clearPassword:
		out.SmtpPassword = nil
	case len(old.SmtpPassword) > 0:
		if old.SmtpHost != host || old.SmtpPort != out.SmtpPort || old.SmtpTlsMode != out.SmtpTlsMode || old.SmtpUsername != user {
			return out, Invalid("修改 SMTP 连接信息后请重新填写或清除已保存的密码")
		}
		out.SmtpPassword = old.SmtpPassword
	}
	if out.SmtpEnabled && user != "" && len(out.SmtpPassword) == 0 {
		return out, Invalid("请填写 SMTP 密码，使用匿名方式时请清空用户名")
	}
	return out, nil
}
