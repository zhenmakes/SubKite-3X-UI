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
	"sync"
	"syscall"
	"time"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/adapters/demopanel"
	"subkite.local/subscriptions/internal/adapters/xui"
	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/config"
	"subkite.local/subscriptions/internal/httpapi"
	"subkite.local/subscriptions/internal/mailbox"
	"subkite.local/subscriptions/internal/reminders"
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
		return healthcheck(ctx)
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
	orders.SetPaymentOrigin(cfg.PublicURL)
	if cfg.XUITestPanelID != "" {
		orders.EnableXUITest(cfg.XUITestPanelID, xui.Client{})
	} else if cfg.XUIDeliveryPanelID != "" {
		orders.EnableXUIDelivery(cfg.XUIDeliveryPanelID, xui.Client{})
	}
	var endpoints []endpoint
	if cmd != "worker" {
		// Finish both binds before starting either HTTP service or the worker.
		// A configuration error cannot leave a half-running installation.
		setup := httpapi.SetupConfig{Token: cfg.SetupToken, PublicURL: cfg.AdminURL, LocalProxy: cfg.LocalProxy}
		endpoints = []endpoint{
			{name: "user", addr: cfg.Addr, handler: httpapi.New(pool, accounts, orders, key)},
			{name: "staff", addr: cfg.AdminAddr, handler: httpapi.NewAdmin(pool, auth.NewStaff(pool, cfg.AdminSecure), orders, key, setup)},
		}
		for i := range endpoints {
			ep := &endpoints[i]
			ep.listener, err = net.Listen("tcp", ep.addr)
			if err != nil {
				return fmt.Errorf("%s listener: %w", ep.name, err)
			}
			defer ep.listener.Close()
		}
	}
	if cmd != "api" {
		if err = orders.Start(context.Background()); err != nil {
			return err
		}
		syncCtx, cancelSync := context.WithCancel(ctx)
		var workers sync.WaitGroup
		workers.Go(func() { orders.RunMaintenance(syncCtx) })
		workers.Go(func() { orders.RunPaymentChecks(syncCtx) })
		workers.Go(func() { orders.RunRefunds(syncCtx) })
		workers.Go(func() { mailbox.New(pool, key, mailbox.Transport{}).Run(syncCtx) })
		workers.Go(func() { reminders.Run(syncCtx, pool) })
		defer func() { cancelSync(); workers.Wait() }()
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
	return serve(ctx, endpoints)
}

type endpoint struct {
	name, addr string
	handler    http.Handler
	listener   net.Listener
}

func serve(ctx context.Context, endpoints []endpoint) error {
	done := make(chan error, len(endpoints))
	servers := make([]*http.Server, 0, len(endpoints))
	for _, ep := range endpoints {
		server := &http.Server{Handler: ep.handler,
			ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 12 * time.Second,
			WriteTimeout: 25 * time.Second, IdleTimeout: time.Minute,
		}
		servers = append(servers, server)
		slog.Info("HTTP service listening", "portal", ep.name, "addr", ep.listener.Addr())
		go func() { done <- fmt.Errorf("%s HTTP server: %w", ep.name, server.Serve(ep.listener)) }()
	}
	var result error
	select {
	case <-ctx.Done():
	case result = <-done:
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	drained := make(chan error, len(servers))
	for _, server := range servers {
		go func() {
			err := server.Shutdown(shutdown)
			if err != nil {
				_ = server.Close()
			}
			drained <- err
		}()
	}
	for range servers {
		result = errors.Join(result, <-drained)
	}
	return result
}

func healthcheck(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	user, admin := config.ListenAddresses(os.Getenv)
	// Share a deadline without making one portal wait for the other.
	results := make(chan error, 2)
	for _, addr := range []string{user, admin} {
		go func() { results <- probe(ctx, client, addr) }()
	}
	return errors.Join(<-results, <-results)
}

func probe(ctx context.Context, client *http.Client, addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(host, port)+"/healthz", nil)
	if err != nil {
		return err
	}
	r, err := client.Do(req)
	if err != nil {
		return err
	}
	r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return errors.New("unhealthy listener")
	}
	return nil
}
