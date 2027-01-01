// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package mailbox

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMailTemplateDefaults(t *testing.T) {
	defaults := Defaults()
	require.Len(t, defaults, 9)
	for i, kind := range []string{"test", "register", "reset", "verify"} {
		template := defaults[i]
		require.Equal(t, kind, template.Kind)
		subject, body, err := Render(template, "站点甲", "001789")
		require.NoError(t, err)
		require.Contains(t, subject, "站点甲")
		require.NotContains(t, subject, "001789")
		require.Contains(t, body, "站点甲")
		if kind == "test" {
			require.NotContains(t, body, "001789")
		} else {
			require.Contains(t, body, "001789")
			require.Contains(t, body, "10 分钟")
		}
	}
	for i, kind := range []string{"expiry", "usage", "ticket", "payment", "delivery"} {
		template := defaults[i+4]
		require.Equal(t, kind, template.Kind)
		const detail = "示例通知 {{site}}"
		subject, body, err := Render(template, "站点甲", detail)
		require.NoError(t, err)
		require.Contains(t, subject, "站点甲")
		require.NotContains(t, subject, detail)
		require.Contains(t, body, detail)
		require.Contains(t, body, "站点甲")
		for _, bad := range []string{"", " ", "bad\x00text"} {
			_, _, err := Render(template, "站点甲", bad)
			require.Error(t, err)
		}
	}
	defaults[0].Subject = "custom"
	require.NotEqual(t, defaults[0], Defaults()[0])
}

func TestMailTemplateValidation(t *testing.T) {
	for _, invalid := range []Template{
		{"unknown", "a", "b"}, {"register", "a", "no code"}, {"reset", "a", "{{site}}"},
		{"test", "{{code}}", "b"}, {"test", "subject", "{{code}}"}, {"register", "{{code}}", "{{code}}"},
		{"test", "  ", "text"}, {"test", "a", "\t\n"}, {"test", "a", "text\rmore"},
		{"test", "a\r\nBcc: someone@example.test", "text"}, {"test", "a", "nul\x00"},
		{"test", "a", "{{name}}"}, {"test", "{{{site}}}", "text"}, {"test", "a", "{{site"},
		{"test", "a", "{{ site }}"}, {"test", strings.Repeat("甲", 121), "text"},
		{"test", "a", strings.Repeat("乙", 2001)},
		{"test", "a", "{{detail}}"}, {"verify", "a", "{{detail}}"},
		{"verify", "{{detail}}", "{{code}}"}, {"reset", "a", "{{detail}} {{code}}"},
		{"payment", "a", "{{site}}"}, {"usage", "a", "{{code}}"},
		{"ticket", "{{detail}}", "{{detail}}"}, {"ticket", "a", "{{detail}} {{code}}"},
		{"expiry", "a", "{{detail}} {{name}}"}, {"delivery", "a", "{{det{{site}}ail}}"},
	} {
		require.Error(t, Validate(invalid))
		_, _, err := Render(invalid, "站点", "001789")
		require.Error(t, err)
	}
	require.NoError(t, Validate(Template{"test", strings.Repeat("甲", 120), strings.Repeat("乙", 2000)}))
	require.NoError(t, Validate(Template{"test", "主题", "第一行\r\n第二行\t第三行"}))
	for _, invalid := range []string{"", "12345", "1234567", "12345a", "１２３４５６"} {
		_, _, err := Render(Defaults()[1], "站点", invalid)
		require.Error(t, err)
	}
	for _, invalid := range []string{"", "\r\n", "a\nBcc: someone@example.test"} {
		_, _, err := Render(Defaults()[0], invalid, "")
		require.Error(t, err)
	}
	subject, body, err := Render(Template{"reset", "{{site}}", "{{site}} {{code}}"}, "{{code}}", "076543")
	require.NoError(t, err)
	require.Equal(t, "{{code}}", subject)
	require.Equal(t, "{{code}} 076543", body)
}
