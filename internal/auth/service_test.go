// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package auth

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCredentials(t *testing.T) {
	valid := "this is a test"
	address := "abc+tag@example.test"
	if canonical, err := credentials("  ABC+Tag@Example.test  ", valid); err != nil || canonical != address {
		t.Fatal("expected normalized plain address")
	}
	for _, input := range []string{
		"", "@", "abc", "abc+tag@", "Name <" + address + ">", address + ",other@example.test",
		strings.Repeat("a", 65) + "@example.test", "a@" + strings.Repeat("a", 255) + ".test",
	} {
		if _, err := credentials(input, valid); err != ErrInvalid {
			t.Errorf("accepted invalid address %q", input)
		}
	}
	for _, input := range []string{"1234567", strings.Repeat("好", 7), strings.Repeat("好", 25), valid + "\xff"} {
		if _, err := credentials(address, input); err != ErrInvalid {
			t.Error("expected invalid password")
		}
	}
	for _, input := range []string{"12345678", " 123456 ", strings.Repeat("好", 24), strings.Repeat("x", 72)} {
		if _, err := credentials(address, input); err != nil {
			t.Error("expected valid password")
		}
	}
}

func requestWithCookie(token string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	r.AddCookie(&http.Cookie{Name: CookieName, Value: token})
	return r
}

func TestOpaqueCookieRoundTrip(t *testing.T) {
	a, hashA := newToken()
	b, hashB := newToken()
	if a == b || bytes.Equal(hashA, hashB) || len(hashA) != 32 || len(a) != 43 {
		t.Fatal("session tokens or digests are invalid")
	}
	s := New(nil, true)
	if !bytes.Equal(s.sessionDigest(requestWithCookie(a)), hashA) {
		t.Fatal("browser token should map back to its stored digest")
	}
	w := httptest.NewRecorder()
	s.cookie(w, a, int(sessionTTL.Seconds()))
	cs := w.Result().Cookies()
	if len(cs) != 1 || cs[0].Name != CookieName || cs[0].Value != a || !cs[0].HttpOnly || !cs[0].Secure ||
		cs[0].Path != "/" || cs[0].Domain != "" || cs[0].SameSite != http.SameSiteLaxMode || cs[0].MaxAge != 604800 {
		t.Fatal("invalid secure session cookie attributes")
	}
}

func TestUnauthenticatedRequests(t *testing.T) {
	s := New(nil, false)
	for _, r := range []*http.Request{
		httptest.NewRequest(http.MethodGet, "/", nil), requestWithCookie(""),
		requestWithCookie("abc"), requestWithCookie(strings.Repeat("!", 43)),
		requestWithCookie(strings.Repeat("A", 42) + "B"),
	} {
		if _, err := s.Current(r); err != ErrUnauthorized {
			t.Fatal("expected unauthorized cookie")
		}
		w := httptest.NewRecorder()
		if err := s.Logout(w, r); err != nil {
			t.Fatal(err)
		}
		cs := w.Result().Cookies()
		if len(cs) != 1 || cs[0].Secure || cs[0].MaxAge != -1 || cs[0].Value != "" {
			t.Fatal("logout should clear the cookie even without a session")
		}
	}
	if err := s.CheckPassword(context.Background(), "", ""); err != ErrUnauthorized {
		t.Fatal("empty confirmation password should be rejected")
	}
}

func TestConcurrentLimiterAndExpiry(t *testing.T) {
	var l limiter
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for range 64 {
		wg.Go(func() {
			if l.allow("same", 12, now) {
				allowed.Add(1)
			}
		})
	}
	wg.Wait()
	if allowed.Load() != 12 || l.allow("same", 12, now.Add(time.Second*59)) {
		t.Fatal("unexpected rate limit before window expires")
	}
	if !l.allow("other", 12, now) || !l.allow("same", 12, now.Add(time.Minute)) || len(l.buckets) != 1 {
		t.Fatal("limits must expire independently and old entries must be collected")
	}
}

func TestLimiterPerAddressAndEmail(t *testing.T) {
	var l limiter
	for range 12 {
		if !l.allowLogin("127.0.0.1:8080", "same@test.local") {
			t.Fatal("blocked before limit")
		}
	}
	if l.allowLogin("127.0.0.2:8081", "same@test.local") || !l.allowLogin("127.0.0.1:8081", "other@test.local") {
		t.Fatal("account limits should be independent of peer")
	}
	if l.buckets["peer:127.0.0.1"].count != 13 {
		t.Fatal("peer address must not include ephemeral port")
	}
}
