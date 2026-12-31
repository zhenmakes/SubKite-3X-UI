// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package lines validates the immutable catalog choices and per-line progress
// stored with an order and its subscription.
package lines

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

const Max = 16

var ErrUnavailable = errors.New("unavailable lines")
var codePattern = regexp.MustCompile("^[A-Z][A-Z0-9_-]{1,23}$")

type Item struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	PanelID   string `json:"panelId,omitempty"`
	InboundID int    `json:"inboundId,omitempty"`
	// Pin the remote endpoint for automatic orders before opening checkout.
	NodeID int `json:"nodeId,omitempty"`
	Port   int `json:"port,omitempty"`
}

func ValidCode(code string) bool {
	switch code {
	case "DIRECT", "ALL", "REJECT", "PROXY":
		return false
	}
	return codePattern.MatchString(code)
}

func ValidName(name string) bool {
	return name != "" && strings.TrimSpace(name) == name && utf8.ValidString(name) &&
		utf8.RuneCountInString(name) <= 48 && strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

func ValidBinding(id string, inbound int) bool {
	if id == "" {
		return inbound == 0
	}
	u, err := uuid.Parse(id)
	return err == nil && u != uuid.Nil && u.String() == id && inbound > 0 && inbound <= 2147483647
}

func valid(items []Item) bool {
	if len(items) == 0 || len(items) > Max {
		return false
	}
	codes, names := map[string]bool{}, map[string]bool{}
	bindings := map[struct {
		panel string
		id    int
	}]bool{}
	for _, v := range items {
		if !ValidCode(v.Code) || !ValidName(v.Name) || codes[v.Code] || names[v.Name] || !ValidBinding(v.PanelID, v.InboundID) {
			return false
		}
		if v.Status != "pending" && v.Status != "ready" && v.Status != "failed" {
			return false
		}
		if v.PanelID != "" {
			k := struct {
				panel string
				id    int
			}{v.PanelID, v.InboundID}
			if bindings[k] {
				return false
			}
			bindings[k] = true
		}
		codes[v.Code], names[v.Name] = true, true
	}
	return true
}

func Decode(raw string) ([]Item, error) {
	var items []Item
	if !utf8.ValidString(raw) || json.Unmarshal([]byte(raw), &items) != nil || !valid(items) {
		return nil, ErrUnavailable
	}
	return items, nil
}

func Encode(items []Item) (string, error) {
	if !valid(items) {
		return "", ErrUnavailable
	}
	b, err := json.Marshal(items)
	return string(b), err
}

// ForPlan runs under the order transaction's plan lock. A disabled line
// invalidates the whole purchase, even when other lines remain available.
func ForPlan(ctx context.Context, tx *sql.Tx, planID string) ([]Item, error) {
	rows, err := tx.QueryContext(ctx, `SELECT l.code,l.name,l.enabled,COALESCE(l.panel_id,''),COALESCE(l.inbound_id,0)
 FROM plan_lines pl JOIN service_lines l ON pl.line_code=l.code
 WHERE pl.plan_id=$1 ORDER BY pl.position`, planID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []Item
	for rows.Next() {
		item := Item{Status: "pending"}
		var enabled bool
		if err = rows.Scan(&item.Code, &item.Name, &enabled, &item.PanelID, &item.InboundID); err != nil {
			return nil, err
		}
		if !enabled {
			return nil, ErrUnavailable
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if !valid(items) {
		return nil, ErrUnavailable
	}
	return items, nil
}
