// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package auth

import (
	"net"
	"sync"
	"time"
)

// This first deployment has one API process. The peer is the TCP peer unless
// a trusted reverse proxy middleware explicitly replaced RemoteAddr.
type limiter struct {
	mu      sync.Mutex
	buckets map[string]bucket
	sweep   time.Time
}

type bucket struct {
	count   int
	expires time.Time
}

func (l *limiter) allowLogin(address, email string) bool {
	if host, _, err := net.SplitHostPort(address); err == nil {
		address = host
	}
	now := time.Now()
	return l.allow("peer:"+address, 120, now) && l.allow("email:"+email, 12, now)
}

func (l *limiter) allow(key string, limit int, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.buckets == nil {
		l.buckets = make(map[string]bucket)
	}
	if !now.Before(l.sweep) {
		for k, b := range l.buckets {
			if !now.Before(b.expires) {
				delete(l.buckets, k)
			}
		}
		l.sweep = now.Add(time.Minute)
	}
	b, ok := l.buckets[key]
	if !ok && len(l.buckets) >= 8192 {
		return false
	}
	if !now.Before(b.expires) {
		b = bucket{expires: now.Add(time.Minute)}
	}
	if b.count >= limit {
		return false
	}
	b.count++
	l.buckets[key] = b
	return true
}
