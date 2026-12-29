// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/adapters/demopanel"
	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/config"
	"subkite.local/subscriptions/internal/httpapi"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil {
		slog.Error("subkite", "error", err)
		os.Exit(1)
	}
}
func run(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: subkite migrate|admin|all|api|worker|healthcheck")
	}
	cmd := args[0]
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
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	pool, err := db.Open(ctx, cfg.Driver, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	accounts := auth.New(pool, cfg.Secure)
	switch cmd {
	case "migrate":
		return db.Migrate(ctx, pool)
	case "admin":
		return accounts.EnsureAdmin(ctx, os.Getenv("SUBKITE_ADMIN_EMAIL"), os.Getenv("SUBKITE_ADMIN_PASSWORD"))
	case "api", "worker", "all":
	default:
		return errors.New("unknown command")
	}
	// A failed migration must prevent both job consumption and HTTP readiness.
	if err := db.Migrate(ctx, pool); err != nil {
		return fmt.Errorf("startup migration failed: %w", err)
	}
	key := cfg.Secret
	if key == nil {
		key, err = pool.AppSecret(ctx)
		if err != nil {
			return errors.New("cannot initialize application secret")
		}
	}
	slog.Info("database ready", "database", pool.DriverName(), "command", cmd)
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
	listener, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return err
	}
	setup := httpapi.SetupConfig{Token: cfg.SetupToken, PublicURL: cfg.PublicURL, LocalProxy: cfg.LocalProxy}
	server := &http.Server{
		Handler:           httpapi.New(pool, accounts, orders, key, setup),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 12 * time.Second,
		WriteTimeout: 25 * time.Second, IdleTimeout: time.Minute,
	}
	slog.Info("local demo listening", "addr", cfg.Addr, "command", cmd, "database", pool.DriverName())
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
