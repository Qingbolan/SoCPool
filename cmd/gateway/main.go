package main

import (
	"context"
	"flag"
	"github.com/Qingbolan/SoCPool/internal/app"
	"github.com/Qingbolan/SoCPool/internal/config"
	"github.com/Qingbolan/SoCPool/internal/httpapi"
	"github.com/Qingbolan/SoCPool/internal/mail"
	"github.com/Qingbolan/SoCPool/internal/postgres"
	"github.com/Qingbolan/SoCPool/internal/quota"
	"github.com/Qingbolan/SoCPool/internal/upstream"
	"github.com/Qingbolan/SoCPool/web"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"
)

func main() {
	if e := run(); e != nil {
		slog.Error("gateway stopped", "error", e)
		os.Exit(1)
	}
}
func run() error {
	path := flag.String("config", "configs/mock.yaml", "config file")
	migrate := flag.Bool("migrate", false, "run schema migrations and exit")
	flag.Parse()
	c, e := config.Load(*path)
	if e != nil {
		return e
	}
	root, cancel := context.WithCancel(context.Background())
	defer cancel()
	store, e := postgres.Open(root, c)
	if e != nil {
		return e
	}
	defer store.Close()
	if *migrate {
		if e = store.Migrate(root); e != nil {
			return e
		}
		return store.Seed(root)
	}
	if e = store.CheckSchema(root); e != nil {
		return e
	}
	if e = store.AcquireLeader(root); e != nil {
		return e
	}
	if e = store.Seed(root); e != nil {
		return e
	}
	if e = store.Recover(root); e != nil {
		return e
	}
	domains, e := store.Domains(root)
	if e != nil {
		return e
	}
	ledger := quota.New(domains)
	holds, e := store.RestoreLedger(root, ledger)
	if e != nil {
		return e
	}
	executor := upstream.New(c)
	defer executor.Close()
	dispatcher := app.NewDispatcher(c, store, executor, ledger)
	for _, h := range holds {
		dispatcher.Hold(h)
	}
	if e = dispatcher.Start(root); e != nil {
		return e
	}
	api, e := httpapi.New(root, store, dispatcher, c, web.Handler())
	if e != nil {
		return e
	}
	server := &http.Server{Addr: c.Listen, Handler: api.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 120 * time.Second, MaxHeaderBytes: 32 << 10}
	errs := make(chan error, 1)
	go func() {
		slog.Info("gateway listening", "address", c.Listen, "profile", c.Profile, "config_hash", c.Hash)
		errs <- server.ListenAndServe()
	}()
	go maintain(root, store, c)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sig)
	select {
	case e = <-errs:
		cancel()
		return e
	case <-sig:
	}
	drain, stopDrain := context.WithTimeout(context.Background(), 15*time.Second)
	_ = dispatcher.Drain(drain)
	stopDrain()
	shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	cancel()
	return server.Shutdown(shutdown)
}
func maintain(ctx context.Context, s *postgres.Store, c *config.Config) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	delivery := mail.New(c)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if e := s.Cleanup(ctx); e != nil {
				slog.Error("retention maintenance failed", "error", e)
			}
			if _, e := s.GenerateReports(ctx, time.Now(), false); e != nil {
				slog.Error("report generation failed", "error", e)
			}
			if c.SMTP.Addr != "" {
				if e := s.DeliverOne(ctx, delivery); e != nil {
					slog.Error("report delivery failed", "error", e)
				}
			}
		}
	}
}
