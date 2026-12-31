// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package billing validates the price list shared by the catalog and checkout.
package billing

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
)

// Period prices the entire term, in minor currency units.
type Period struct {
	Months     int    `json:"months"`
	PriceMinor string `json:"priceMinor"`
}

// Amount returns zero for an invalid price.
func (p Period) Amount() int64 {
	n, err := strconv.ParseInt(p.PriceMinor, 10, 64)
	if err != nil || n < 1 || n > 99999999 || strconv.FormatInt(n, 10) != p.PriceMinor {
		return 0
	}
	return n
}

var errInvalid = errors.New("invalid billing periods")

func normalize(periods []Period) error {
	seen := map[int]bool{}
	for _, p := range periods {
		switch p.Months {
		case 1, 3, 6, 12:
		default:
			return errInvalid
		}
		if seen[p.Months] || p.Amount() == 0 {
			return errInvalid
		}
		seen[p.Months] = true
	}
	slices.SortFunc(periods, func(a, b Period) int { return a.Months - b.Months })
	return nil
}

// Encode sorts periods in place. Fixed-day plans always store the empty array.
func Encode(periods []Period) (string, error) {
	if len(periods) == 0 {
		return "[]", nil
	}
	if err := normalize(periods); err != nil {
		return "", err
	}
	data, err := json.Marshal(periods)
	return string(data), err
}

// Decode validates the entire catalog entry before any price is used.
func Decode(raw string) ([]Period, error) {
	var periods []Period
	if json.Unmarshal([]byte(raw), &periods) != nil || periods == nil || normalize(periods) != nil {
		return nil, errInvalid
	}
	return periods, nil
}

func Price(raw string, months int) (int64, bool) {
	periods, err := Decode(raw)
	if err != nil {
		return 0, false
	}
	for _, p := range periods {
		if p.Months == months {
			return p.Amount(), true
		}
	}
	return 0, false
}
