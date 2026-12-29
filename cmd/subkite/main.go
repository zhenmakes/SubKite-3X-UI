// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/adapters/demopanel"
	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/httpapi"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx); err != nil {
		slog.Error("subkite", "error", err)
		os.Exit(1)
	}
}
func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func run(ctx context.Context) error {
	if len(os.Args) != 2 {
		return errors.New("usage: subkite migrate|admin|all|api|worker|healthcheck")
	}
	cmd := os.Args[1]
	if cmd == "healthcheck" {
		c := &http.Client{Timeout: 3 * time.Second}
		r, e := c.Get("http://127.0.0.1:18090/healthz")
		if e != nil {
			return e
		}
		defer r.Body.Close()
		if r.StatusCode != 200 {
			return errors.New("unhealthy")
		}
		return nil
	}
	if os.Getenv("SUBKITE_MODE") != "demo" {
		return errors.New("only local demo mode is implemented, set SUBKITE_MODE=demo")
	}
	dsn := os.Getenv("SUBKITE_DATABASE_URL")
	if dsn == "" {
		return errors.New("SUBKITE_DATABASE_URL is required")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return errors.New("invalid SUBKITE_DATABASE_URL")
	}
	if cfg.ConnConfig.Database != "subkite_dev" && cfg.ConnConfig.Database != "subkite_test" {
		return errors.New("use a dedicated subkite_dev or subkite_test database")
	}
	cfg.MaxConns = 16
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return errors.New("cannot create connection pool")
	}
	defer pool.Close()
	if pool.Ping(ctx) != nil {
		return errors.New("cannot reach demo database")
	}
	addr := env("SUBKITE_ADDR", "127.0.0.1:18090")
	public, err := url.Parse(env("SUBKITE_PUBLIC_URL", "http://127.0.0.1:18090"))
	if err != nil || (public.Hostname() != "127.0.0.1" && public.Hostname() != "localhost") || (public.Scheme != "http" && public.Scheme != "https") {
		return errors.New("SUBKITE_PUBLIC_URL must be a local origin")
	}
	accounts := auth.New(pool, public.Scheme == "https")
	switch cmd {
	case "migrate":
		return db.Migrate(ctx, pool)
	case "admin":
		return accounts.EnsureAdmin(ctx, os.Getenv("SUBKITE_ADMIN_EMAIL"), os.Getenv("SUBKITE_ADMIN_PASSWORD"))
	case "api", "worker", "all":
	default:
		return errors.New("unknown command")
	}
	key, err := hex.DecodeString(os.Getenv("SUBKITE_PAYMENT_KEY"))
	if err != nil || len(key) != 32 {
		return errors.New("SUBKITE_PAYMENT_KEY must be 32 random bytes in hex")
	}
	panel := demopanel.Panel{Pool: pool, Offline: os.Getenv("SUBKITE_DEMO_OFFLINE")}
	orders, err := commerce.New(pool, panel, key, cmd != "api")
	if err != nil {
		return err
	}
	if cmd != "api" {
		if err = orders.Start(context.Background()); err != nil {
			return err
		}
		defer func() {
			timeout, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			if err := orders.Stop(timeout); err != nil {
				slog.Warn("worker shutdown timeout")
			}
		}()
	}
	if cmd == "worker" {
		<-ctx.Done()
		return nil
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	server := &http.Server{Handler: httpapi.New(pool, accounts, orders), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 12 * time.Second, WriteTimeout: 25 * time.Second, IdleTimeout: time.Minute}
	slog.Info("local demo listening", "addr", addr, "command", cmd)
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	select {
	case <-ctx.Done():
		timeout, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(timeout)
	case e := <-done:
		return fmt.Errorf("http: %w", e)
	}
}
