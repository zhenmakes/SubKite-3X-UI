// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"database/sql"
	"math"
	"time"

	"subkite.local/subscriptions/internal/adapters/xui"
	"subkite.local/subscriptions/internal/inbox"
	"subkite.local/subscriptions/internal/lines"
	"subkite.local/subscriptions/internal/reminders"
	"subkite.local/subscriptions/internal/store"
)

// Record the intent in the same transaction as the local access change.
// Database state survives a stopped worker and a panel outage.
func requestSync(ctx context.Context, tx *sql.Tx, id string, accessChange bool) error {
	if _, err := tx.ExecContext(ctx, "UPDATE subscriptions SET xui_sync_pending=true WHERE id=$1 AND xui_delivery", id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE xui_clients SET next_check=0,
		access_revision=access_revision+CASE WHEN $2 THEN 1 ELSE 0 END WHERE subscription_id=$1`, id, accessChange)
	return err
}

func RequestOwnerSync(ctx context.Context, tx *sql.Tx, owner string) error {
	if _, err := tx.ExecContext(ctx, "UPDATE subscriptions SET xui_sync_pending=true WHERE owner_id=$1 AND xui_delivery", owner); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE xui_clients SET next_check=0,access_revision=access_revision+1 WHERE subscription_id IN (SELECT id FROM subscriptions WHERE owner_id=$1 AND xui_delivery)", owner)
	return err
}

func (s *Service) syncDue(ctx context.Context) {
	now := time.Now().Unix()
	rows, err := s.pool.QueryContext(ctx, `SELECT c.subscription_id FROM xui_clients c
 JOIN subscriptions s ON s.id=c.subscription_id WHERE c.panel_id=$1 AND c.next_check<=$2 AND c.lease_until<=$2
 AND s.auto_delivery=$3 AND (s.delivered_version=s.version OR s.xui_sync_pending)
 ORDER BY c.next_check,c.subscription_id LIMIT 16`, s.xui.id, now, s.xui.automatic)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		_ = s.syncOne(ctx, id)
	}
}

func (s *Service) syncOne(parent context.Context, id string) error {
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	lease, err := s.claimClient(ctx, id, true)
	if err != nil || lease == nil {
		return err
	}
	defer lease.release()
	sub, err := store.New(s.pool).FindSubscription(ctx, id)
	if err != nil {
		return err
	}
	var active bool
	if err = s.pool.QueryRowContext(ctx, "SELECT disabled_at IS NULL FROM users WHERE id=$1", sub.OwnerID).Scan(&active); err != nil {
		return err
	}
	items, err := lines.Decode(sub.LineSnapshot)
	if err != nil {
		return ErrUnavailable
	}
	t, _, err := s.target(ctx, sub, items)
	if err != nil {
		return ErrUnavailable
	}
	settled := sub.DeliveredVersion == sub.Version
	sampled := time.Now().UTC()
	due := settled && resetDue(sub, sampled)
	applying := sub.ResetPreviousQuota > 0
	confirmed := false
	var got xui.ClientState
	requireReading := false
	if sub.RefundHold && sub.ExpiresAt.Valid {
		if err = s.pool.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM order_refunds f JOIN orders o ON o.id=f.order_id
			WHERE o.subscription_id=$1 AND f.state IN ('requested','approved'))`, id).Scan(&requireReading); err != nil {
			return err
		}
	}
	// Do not promote the disabled preparation phase or unfinished extensions.
	// The delivery job will take over again after a resume.
	restricted := sub.Paused || !active || sub.UsedBytes >= sub.QuotaBytes || sub.UsageReview ||
		(sub.ExpiresAt.Valid && !time.Now().Before(sub.ExpiresAt.Time))
	if sub.ExpiresAt.Valid && (settled || restricted) {
		t.Enabled = !restricted
		err = s.xui.connections.WithConnection(ctx, s.xui.id, func(base, token string) error {
			var e error
			got, e = s.xui.client.InspectClient(ctx, base, token, t)
			if e != nil {
				return ErrUnavailable
			}
			if !got.Exists {
				if !t.Enabled && !due && !applying && !requireReading {
					return nil
				}
				return ErrUnavailable
			}
			if !validUsage(got) && t.Enabled && (sub.UsedBytes > 0 || due || applying) {
				return ErrUnavailable
			}
			if validUsage(got) {
				total := got.Uploaded + got.Downloaded
				if total >= sub.QuotaBytes || total < sub.UsedBytes {
					t.Enabled = false
				}
				if applying && total >= sub.UsedBytes {
					t.PreviousQuota = sub.ResetPreviousQuota
				}
			}
			if got.Enabled != t.Enabled || lease.unconfirmed || t.PreviousQuota > 0 {
				// Only a confirmed local access change can re-enable a remotely
				// disabled client. Never recreate missing clients from the sampler.
				if t.Enabled && lease.access == lease.applied && (!got.Enabled || t.PreviousQuota == 0) {
					return ErrUnavailable
				}
				if !t.Enabled && t.PreviousQuota == 0 && applying {
					// A pause must still work before a lower monthly limit has
					// reached the panel. A pause-only write never alters quota.
					t.Quota = max(t.Quota, sub.ResetPreviousQuota)
				}
				state, e := lease.apply(ctx, base, token, t)
				if e != nil || !state.Exists || state.Enabled != t.Enabled || (t.PreviousQuota > 0 && !state.Matches) {
					return ErrUnavailable
				}
				confirmed = t.PreviousQuota > 0
				// For refunds only a reading taken after suspension is authoritative.
				if requireReading || validUsage(state) {
					got = state
				}
			} else if t.Enabled && !got.Matches {
				return ErrUnavailable
			}
			if (due || applying || requireReading) && !validUsage(got) {
				return ErrUnavailable
			}
			return nil
		})
	}
	// Persist aggregate counters once, never once per attached inbound. A
	// regression freezes access rather than granting an extra traffic budget.
	return s.pool.InTx(ctx, func(tx *sql.Tx) error {
		current, e := s.locked(tx).LockSubscription(ctx, id)
		if e != nil {
			return e
		}
		var enabled bool
		if e = tx.QueryRowContext(ctx, "SELECT disabled_at IS NULL FROM users WHERE id=$1", sub.OwnerID).Scan(&enabled); e != nil {
			return e
		}
		if current.Version != sub.Version || current.DeliveredVersion != sub.DeliveredVersion || current.Paused != sub.Paused ||
			current.ResetPreviousQuota != sub.ResetPreviousQuota || current.UsageReview != sub.UsageReview || enabled != active {
			return nil
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		next := now.Add(time.Minute)
		if err != nil {
			next = now.Add(20 * time.Second)
		}
		res, e := tx.ExecContext(ctx, `UPDATE xui_clients SET next_check=$1,applied_revision=CASE WHEN $6 THEN access_revision ELSE applied_revision END
 WHERE subscription_id=$2 AND lease_id=$3 AND lease_until>$4 AND access_revision=$5`, next.Unix(), id, lease.id, now.Unix(), lease.access, err == nil)
		if e != nil {
			return e
		}
		if n, e := res.RowsAffected(); e != nil || n != 1 {
			// A concurrent access change is still queued with its new revision.
			return e
		}
		if err == nil && validUsage(got) {
			total := got.Uploaded + got.Downloaded
			if total < current.UsedBytes {
				if !current.UsageReview {
					if !current.Paused {
						if e = inbox.Add(ctx, tx, current.OwnerID, "subscription.pause", id, current.PlanName); e != nil {
							return e
						}
					}
					if e = audit(ctx, tx, "", id, "usage.regression", "xui"); e != nil {
						return e
					}
				}
				_, e = tx.ExecContext(ctx, "UPDATE subscriptions SET usage_review=true,paused=true,usage_checked_at=$2 WHERE id=$1", id, now)
			} else {
				if !due {
					if e = reminders.Usage(ctx, tx, current, total, now); e != nil {
						return e
					}
				}
				_, e = tx.ExecContext(ctx, `UPDATE subscriptions SET used_bytes=$2,usage_at=$3,usage_checked_at=$3,
     usage_review=false WHERE id=$1`, id, total, now)
				if e == nil && due && !applying && resetDue(current, now) {
					current.UsedBytes = total
					return s.resetQuota(ctx, tx, &current, now)
				}
			}
			if e != nil {
				return e
			}
		}
		_, e = tx.ExecContext(ctx, `UPDATE subscriptions SET xui_sync_pending=$2,
			reset_previous_quota=CASE WHEN $3 THEN 0 ELSE reset_previous_quota END WHERE id=$1`,
			id, err != nil || (applying && !confirmed), err == nil && confirmed)
		return e
	})
}

func validUsage(state xui.ClientState) bool {
	return state.UsageKnown && state.Uploaded >= 0 && state.Downloaded >= 0 && state.Uploaded <= math.MaxInt64-state.Downloaded
}
