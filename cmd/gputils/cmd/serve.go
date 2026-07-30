package cmd

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/maxzanoga/gputils/internal/api"
	"github.com/maxzanoga/gputils/internal/collector"
	"github.com/maxzanoga/gputils/internal/config"
	"github.com/maxzanoga/gputils/internal/controller"
	"github.com/maxzanoga/gputils/internal/gpu"
	"github.com/maxzanoga/gputils/internal/host"
	"github.com/maxzanoga/gputils/internal/storage"
	"github.com/maxzanoga/gputils/internal/web"
	"github.com/spf13/cobra"
)

const teardownTimeout = 10 * time.Second

var ManagerFactory = func() (gpu.Manager, error) { return gpu.NewNVML() }

func waitTimeout(wg *sync.WaitGroup, d time.Duration) bool {
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Run HTTP API + Web UI + fan controller",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(configPath)
		if err != nil {
			return err
		}
		mgr, err := ManagerFactory()
		if err != nil {
			return err
		}
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		return runServe(ctx, cfg, configPath, mgr)
	},
}

func runServe(parent context.Context, cfg *config.Config, cfgPath string, mgr gpu.Manager) error {
	ctx, stop := context.WithCancel(parent)

	var wg sync.WaitGroup
	var store *storage.Store
	var err error
	defer func() {
		stop()
		if !waitTimeout(&wg, teardownTimeout) {
			log.Printf("gputils serve: background workers did not stop within %s, abandoning teardown", teardownTimeout)
			return
		}
		if store != nil {
			if err := store.Close(); err != nil {
				log.Printf("gputils serve: close storage: %v", err)
			}
		}
		if err := mgr.Shutdown(); err != nil {
			log.Printf("gputils serve: shutdown gpu manager: %v", err)
		}
	}()

	ctrl := controller.New(mgr, cfg)
	ctrl.ApplyPowerOnce()
	wg.Add(1)
	go func() {
		defer wg.Done()
		ctrl.Run(ctx)
	}()

	if cfg.Storage.Enabled {
		store, err = storage.Open(cfg.Storage.Path)
		if err != nil {
			return err
		}
		col := collector.New(mgr, store,
			time.Duration(cfg.Storage.IntervalSeconds)*time.Second,
			time.Duration(cfg.Storage.RetentionDays)*24*time.Hour)
		wg.Add(1)
		go func() {
			defer wg.Done()
			col.Run(ctx)
		}()
	}

	hostSampler := host.New()
	wg.Add(1)
	go func() {
		defer wg.Done()
		hostSampler.Run(ctx)
	}()

	mux := http.NewServeMux()
	apiSrv := api.New(mgr, cfg.Server.APIKey).WithSettings(ctrl, cfg, cfgPath).WithHost(hostSampler)
	if store != nil {
		apiSrv = apiSrv.WithStorage(store, cfg.Storage.RetentionDays)
	}
	apiSrv.Routes(mux)
	webSrv, err := web.New(mgr, cfg.Server.WebAuth.Username, cfg.Server.WebAuth.Password, cfg.Server.SessionSecret)
	if err != nil {
		return err
	}
	webSrv.SetAPI(apiSrv)
	webSrv.Routes(mux)

	hsrv := &http.Server{Addr: cfg.Server.Listen, Handler: mux}
	errCh := make(chan error, 1)
	go func() {
		log.Printf("gputils serve: listening on %s", cfg.Server.Listen)
		if err := hsrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
	case err := <-errCh:
		if err != nil {
			return err
		}
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return hsrv.Shutdown(shutdownCtx)
}
