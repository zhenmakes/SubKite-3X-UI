// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package mailbox sends the site's own transactional emails.
package mailbox

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Template is plain text. Secrets and reminder details are body-only.
type Template struct {
	Kind, Subject, Body string
}

func Defaults() []Template {
	const reminderBody = "{{detail}}\n\n你可以在 {{site}} 的通知设置中管理此类邮件。"
	return []Template{
		{"test", "【{{site}}】邮件发送测试", "你收到这封邮件，说明 {{site}} 的邮件服务已成功投递到此邮箱。"},
		{"register", "【{{site}}】注册验证码", "你正在注册 {{site}} 账号。\n\n验证码为 {{code}}，10 分钟内有效。请勿将验证码告诉他人。\n\n如果你没有申请注册，请忽略这封邮件。"},
		{"reset", "【{{site}}】重置密码验证码", "你正在重置 {{site}} 账号的密码。\n\n验证码为 {{code}}，10 分钟内有效。请勿将验证码告诉他人。\n\n如果你没有申请重置，请忽略这封邮件，原密码仍然有效。"},
		{"verify", "【{{site}}】验证通知邮箱", "你正在验证 {{site}} 账号的通知邮箱。\n\n验证码为 {{code}}，10 分钟内有效。请勿将验证码告诉他人。\n\n如果你没有申请验证，请忽略这封邮件。"},
		{"expiry", "【{{site}}】订阅即将到期", reminderBody},
		{"usage", "【{{site}}】订阅流量提醒", reminderBody},
		{"ticket", "【{{site}}】工单有新进展", reminderBody},
		{"payment", "【{{site}}】订单付款结果", reminderBody},
		{"delivery", "【{{site}}】订阅交付结果", reminderBody},
	}
}

func validLine(s string) bool {
	return strings.TrimSpace(s) != "" && utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}

func validBody(s string) bool {
	if strings.TrimSpace(s) == "" || !utf8.ValidString(s) {
		return false
	}
	for _, c := range strings.ReplaceAll(s, "\r\n", "\n") {
		if c != '\n' && c != '\t' && unicode.IsControl(c) {
			return false
		}
	}
	return true
}

func reminderKind(kind string) bool {
	switch kind {
	case "expiry", "usage", "ticket", "payment", "delivery":
		return true
	}
	return false
}

func Validate(t Template) error {
	if !validLine(t.Subject) || utf8.RuneCountInString(t.Subject) > 120 ||
		strings.ContainsAny(strings.ReplaceAll(t.Subject, "{{site}}", ""), "{}") {
		return errors.New("主题须为 1 至 120 个字符，仅支持 {{site}}，不能换行")
	}
	if !validBody(t.Body) || utf8.RuneCountInString(t.Body) > 2000 {
		return errors.New("邮件正文须为 1 至 2000 个字符")
	}
	var required string
	switch t.Kind {
	case "register", "reset", "verify":
		required = "{{code}}"
	case "test":
	default:
		if !reminderKind(t.Kind) {
			return errors.New("未知的邮件模板")
		}
		required = "{{detail}}"
	}
	if required != "" && !strings.Contains(t.Body, required) {
		return errors.New("邮件正文须保留 " + required)
	}
	remove := strings.NewReplacer("{{site}}", "", "{{code}}", "", "{{detail}}", "")
	if strings.ContainsAny(remove.Replace(t.Body), "{}") ||
		(required != "{{code}}" && strings.Contains(t.Body, "{{code}}")) ||
		(required != "{{detail}}" && strings.Contains(t.Body, "{{detail}}")) {
		return errors.New("请检查邮件正文中的占位符")
	}
	return nil
}

// Render accepts a six-digit code or a public reminder summary, according
// to the template kind. It never receives a ticket body or subscription URL.
func Render(t Template, siteName, value string) (subject, body string, err error) {
	if err := Validate(t); err != nil {
		return "", "", err
	}
	if !validLine(siteName) || utf8.RuneCountInString(siteName) > 48 {
		return "", "", errors.New("请检查站点名称")
	}
	if reminderKind(t.Kind) {
		if !validBody(value) {
			return "", "", errors.New("提醒详情无效")
		}
	} else if t.Kind != "test" && (len(value) != 6 || strings.Trim(value, "0123456789") != "") {
		return "", "", errors.New("验证码格式无效")
	}
	// A placeholder in a site name or detail is never expanded again.
	r := strings.NewReplacer("{{site}}", siteName, "{{code}}", value, "{{detail}}", value)
	return r.Replace(t.Subject), r.Replace(t.Body), nil
}
