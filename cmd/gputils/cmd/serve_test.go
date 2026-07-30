package cmd

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/maxzanoga/gputils/internal/config"
	"github.com/maxzanoga/gputils/internal/fancurve"
	"github.com/maxzanoga/gputils/internal/gpu/fake"
)

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func serveTestConfig(t *testing.T) (*config.Config, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	cfg := &config.Config{
		Server: config.Server{
			Listen:        "127.0.0.1:0",
			APIKey:        "secret",
			SessionSecret: "session",
			WebAuth:       config.WebAuth{Username: "u", Password: "p"},
		},
		Power: config.Power{Mode: "off"},
		Fan: config.Fan{
			Enabled:               true,
			UpdateIntervalSeconds: 1,
			CriticalTempCelsius:   90,
			Curve: []fancurve.Range{
				{MinTemp: 0, MaxTemp: 50, FanSpeed: 30, Hysteresis: 3},
				{MinTemp: 50, MaxTemp: 100, FanSpeed: 80, Hysteresis: 3},
			},
		},
		Storage: config.Storage{
			Enabled:         true,
			Path:            filepath.Join(dir, "gputils.db"),
			IntervalSeconds: 1,
			RetentionDays:   1,
		},
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	return cfg, path
}

func TestServeTeardownRestoresFansBeforeManagerShutdown(t *testing.T) {
	mgr := fake.New(2)
	mgr.SetTemp(0, 95)
	mgr.SetTemp(1, 95)
	cfg, path := serveTestConfig(t)

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- runServe(ctx, cfg, path, mgr) }()

	waitFor(t, "critical temp to pin fans to manual", func() bool {
		return mgr.FanSpeed(0, 0) == 100 && !mgr.IsFanAuto(0, 0)
	})

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("runServe: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("runServe did not return after cancel")
	}

	for i := 0; i < mgr.Count(); i++ {
		for fi := 0; fi < 2; fi++ {
			if !mgr.IsFanAuto(i, fi) {
				t.Errorf("gpu %d fan %d left under manual control after shutdown", i, fi)
			}
		}
	}
	if mgr.UsedAfterShutdown() {
		t.Fatal("gpu manager was used after Shutdown")
	}
}

func TestServeTeardownWithFanControlDisabled(t *testing.T) {
	mgr := fake.New(1)
	cfg, path := serveTestConfig(t)
	cfg.Fan.Enabled = false

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- runServe(ctx, cfg, path, mgr) }()

	waitFor(t, "collector to record a sample", func() bool {
		return mgr.FanSpeed(0, 0) >= 0
	})

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("runServe: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("runServe did not return after cancel")
	}
	if mgr.UsedAfterShutdown() {
		t.Fatal("gpu manager was used after Shutdown")
	}
}
