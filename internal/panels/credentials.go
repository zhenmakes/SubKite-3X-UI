// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package panels

import (
	"encoding/json"
	"errors"
	"strings"

	"subkite.local/subscriptions/internal/adapters/xui"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/secretbox"
	"subkite.local/subscriptions/internal/store"
)

// The web base path is often an access secret. Keep it with the token and
// authenticate the public origin and ID so credentials cannot be redirected.
type credentials struct {
	Path  string
	Token string
}

func binding(row store.ManagedPanel) []byte {
	return []byte(row.ID + "\x00" + row.Origin)
}

func (s *Service) open(row store.ManagedPanel) (credentials, error) {
	box, err := secretbox.New(s.key, "3x-ui")
	if err != nil {
		return credentials{}, ErrKey
	}
	plain, err := box.Open(nil, nil, row.Credentials, binding(row))
	if err != nil {
		return credentials{}, ErrKey
	}
	defer clear(plain)
	var c credentials
	if json.Unmarshal(plain, &c) != nil || c.Token == "" {
		return credentials{}, ErrKey
	}
	return c, nil
}

func value(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func (s *Service) configure(row *store.ManagedPanel, in contract.PanelInput) error {
	base, token := strings.TrimSpace(value(in.BaseURL)), value(in.Token)
	if base == "" && token == "" && row.Revision != 0 {
		return nil
	}
	if len(token) < 16 || len(token) > 512 || strings.IndexFunc(token, func(c rune) bool { return c < 33 || c > 126 }) >= 0 {
		return Invalid("请填写 16 至 512 个可见 ASCII 字符的 API 令牌。填写面板地址时必须重新输入令牌")
	}
	var c credentials
	if base == "" {
		if row.Revision == 0 {
			return Invalid("请填写主控面板的 HTTPS 地址")
		}
		old, err := s.open(*row)
		if err != nil {
			return err
		}
		c.Path = old.Path
	} else {
		origin, path, err := xui.NormalizeBase(base)
		if err != nil || len(base) > 1024 {
			return Invalid("请使用公网 HTTPS 主控地址，可包含管理路径，请勿填写 API 接口、查询参数或账号密码")
		}
		row.Origin = origin
		row.HasBasePath = path != ""
		c.Path = path
	}
	c.Token = token
	for _, field := range []string{in.Name, in.Reason} {
		if strings.Contains(field, token) || c.Path != "" && strings.Contains(field, c.Path) {
			return Invalid("面板名称和操作原因不能包含令牌或管理路径")
		}
	}
	if strings.Contains(row.Origin, token) {
		return Invalid("面板源站不能包含令牌")
	}
	box, err := secretbox.New(s.key, "3x-ui")
	if err != nil {
		return ErrKey
	}
	plain, err := json.Marshal(c)
	if err != nil {
		return errors.New("cannot encode panel credentials")
	}
	defer clear(plain)
	row.Credentials = box.Seal(nil, nil, plain, binding(*row))
	return nil
}
