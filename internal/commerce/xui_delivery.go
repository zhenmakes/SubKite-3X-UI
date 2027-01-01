// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"subkite.local/subscriptions/internal/adapters/xui"
	"subkite.local/subscriptions/internal/lines"
	"subkite.local/subscriptions/internal/profile"
	"subkite.local/subscriptions/internal/store"
)

// The lease outlives the bounded network operation. It also serializes
// independent worker processes, without a database transaction during I/O.
type clientLease struct {
	service         *Service
	sub, id         string
	unconfirmed     bool
	access, applied int64
}

func (s *Service) claimClient(ctx context.Context, sub string, dueOnly bool) (*clientLease, error) {
	if s.xui == nil {
		return nil, ErrDisabled
	}
	l := &clientLease{service: s, sub: sub, id: uuid.NewString()}
	now := time.Now()
	err := s.pool.QueryRowContext(ctx, `UPDATE xui_clients SET lease_id=$1,lease_until=$2
 WHERE subscription_id=$3 AND panel_id=$4 AND lease_until<=$5 AND (NOT $6 OR next_check<=$5)
 AND EXISTS (SELECT 1 FROM subscriptions WHERE id=$3 AND auto_delivery=$7)
 RETURNING unconfirmed,access_revision,applied_revision`, l.id, now.Add(time.Minute).Unix(), sub, s.xui.id, now.Unix(), dueOnly, s.xui.automatic).Scan(&l.unconfirmed, &l.access, &l.applied)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return l, nil
}

func (l *clientLease) release() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _ = l.service.pool.ExecContext(ctx, "UPDATE xui_clients SET lease_id='',lease_until=0 WHERE subscription_id=$1 AND lease_id=$2", l.sub, l.id)
}

func (l *clientLease) mark(ctx context.Context, flag bool) error {
	result, err := l.service.pool.ExecContext(ctx, "UPDATE xui_clients SET unconfirmed=$3 WHERE subscription_id=$1 AND lease_id=$2 AND lease_until>$4", l.sub, l.id, flag, time.Now().Unix())
	if err != nil {
		return err
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		return ErrConflict
	}
	l.unconfirmed = flag
	return nil
}

// Mark the operation before the first possible write. A crash after the
// panel committed must not turn an unconfirmed remote result into success.
func (l *clientLease) apply(ctx context.Context, base, token string, t xui.ClientTarget) (xui.ClientState, error) {
	t.ForceApply = l.unconfirmed
	if err := l.mark(ctx, true); err != nil {
		return xui.ClientState{}, err
	}
	got, err := l.service.xui.client.EnsureClient(ctx, base, token, t)
	if err != nil {
		return got, ErrUnavailable
	}
	if err = l.mark(ctx, false); err != nil {
		return got, err
	}
	return got, nil
}

func (s *Service) ensurePanelClient(ctx context.Context, d delivery, a Deliver, items []lines.Item, lease *clientLease) (bool, error) {
	// Recheck the task after taking the lease. An older job can have been
	// superseded by a manual retry or another version while waiting.
	err := s.pool.InTx(ctx, func(tx *sql.Tx) error {
		current, err := s.lockDelivery(ctx, tx, a.Order)
		if err != nil {
			return err
		}
		if !current.current(a) || current.sub.ExpiresAt.Valid != d.sub.ExpiresAt.Valid {
			return ErrConflict
		}
		var active bool
		if err = tx.QueryRowContext(ctx, "SELECT disabled_at IS NULL FROM users WHERE id=$1", d.sub.OwnerID).Scan(&active); err != nil {
			return err
		}
		if !active || current.sub.Paused {
			return river.JobSnooze(time.Minute)
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrConflict) {
			return false, nil
		}
		return false, err
	}
	return s.applyPanelTarget(ctx, d.sub, items, lease)
}

func (s *Service) applyPanelTarget(ctx context.Context, sub store.Subscription, items []lines.Item, lease *clientLease) (bool, error) {
	for i := range items {
		items[i].Status = "failed"
	}
	t, endpoints, err := s.target(ctx, sub, items)
	if err != nil {
		return false, nil
	}
	if sub.ExpiresAt.Valid && !time.Now().Before(sub.ExpiresAt.Time) {
		return false, nil
	}
	avail, err := s.selection(ctx, s.pool)
	if err != nil {
		return false, nil
	}
	selected, err := s.selectLines(items, avail)
	if err != nil || !slices.Equal(endpoints, selected) {
		return false, nil
	}
	t.Enabled = sub.ExpiresAt.Valid && sub.UsedBytes < sub.QuotaBytes
	t.UpdateDisabled = sub.ExpiresAt.Valid && !t.Enabled
	var got xui.ClientState
	err = s.xui.connections.WithConnection(ctx, s.xui.id, func(base, token string) error {
		var e error
		got, e = lease.apply(ctx, base, token, t)
		if e != nil || !got.Matches || !got.Exists {
			return ErrUnavailable
		}
		if t.Enabled {
			// Do not declare delivery complete if the panel has no usable links.
			_, e = s.render(ctx, base, token, t, items, endpoints, "mihomo")
		}
		return e
	})
	ready := err == nil
	for i, item := range items {
		if ready || (!t.Enabled && !got.Enabled && len(got.InboundIDs) < len(items) && slices.Contains(got.InboundIDs, item.InboundID)) {
			items[i].Status = "ready"
		}
	}
	return ready, nil
}

// 3X-UI v3.13 lists links in inbound ID order. Require a single endpoint
// per inbound and verify its port before restoring the purchased order.
func (s *Service) render(ctx context.Context, base, token string, t xui.ClientTarget, items []lines.Item, targets []endpoint, format string) ([]byte, error) {
	links, err := s.xui.client.ClientLinks(ctx, base, token, t)
	if err != nil || len(links) != len(items) {
		return nil, ErrUnavailable
	}
	order := slices.Clone(t.InboundIDs)
	slices.Sort(order)
	names, ordered := make([]string, len(items)), make([]string, len(items))
	for i, item := range items {
		at, ok := slices.BinarySearch(order, item.InboundID)
		if !ok {
			return nil, ErrUnavailable
		}
		u, e := url.Parse(links[at])
		if e != nil || u.User == nil || u.User.Username() != t.UUID || u.Port() != strconv.Itoa(targets[i].Port) {
			return nil, ErrUnavailable
		}
		names[i], ordered[i] = item.Name, links[at]
	}
	data, err := profile.Render(ordered, names, format)
	if err != nil {
		return nil, ErrUnavailable
	}
	return data, nil
}

// TestProfile performs authorized reads only. Recheck owner access, expiry,
// revocation and version after network I/O, before exposing any link.
func (s *Service) TestProfile(ctx context.Context, secret string, sub store.Subscription, format string) ([]byte, error) {
	if format != "" && format != "mihomo" && format != "base64" {
		return nil, ErrInvalid
	}
	if !sub.XuiDelivery || s.xui == nil {
		return nil, ErrDisabled
	}
	items, err := readyLines(sub.LineSnapshot)
	if err != nil {
		return nil, err
	}
	t, targets, err := s.target(ctx, sub, items)
	if err != nil {
		return nil, err
	}
	t.Enabled = true
	var payload []byte
	err = s.xui.connections.WithConnection(ctx, s.xui.id, func(base, token string) error {
		var err error
		payload, err = s.render(ctx, base, token, t, items, targets, format)
		return err
	})
	if err != nil {
		return nil, ErrUnavailable
	}
	current, err := s.Download(ctx, secret)
	if err != nil || current.ID != sub.ID || current.Version != sub.Version || current.LinkRevision != sub.LinkRevision {
		return nil, sql.ErrNoRows
	}
	return payload, nil
}
