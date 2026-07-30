package controller

import (
	"context"
	"testing"
	"time"

	"github.com/maxzanoga/gputils/internal/config"
	"github.com/maxzanoga/gputils/internal/fancurve"
	"github.com/maxzanoga/gputils/internal/gpu/fake"
)

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func newCfg() *config.Config {
	return &config.Config{
		Power: config.Power{Mode: "all", LimitWatts: 250},
		Fan: config.Fan{
			Enabled:               true,
			UpdateIntervalSeconds: 1,
			CriticalTempCelsius:   90,
			Curve: []fancurve.Range{
				{MinTemp: 0, MaxTemp: 50, FanSpeed: 30, Hysteresis: 3},
				{MinTemp: 50, MaxTemp: 80, FanSpeed: 70, Hysteresis: 3},
				{MinTemp: 80, MaxTemp: 100, FanSpeed: 100, Hysteresis: 0},
			},
		},
	}
}

func TestApplyPowerAll(t *testing.T) {
	m := fake.New(2)
	c := New(m, newCfg())
	c.ApplyPowerOnce()
	for i := 0; i < 2; i++ {
		s, _ := m.Snapshot(i)
		if s.Power.LimitW != 250 {
			t.Errorf("gpu %d limit=%d", i, s.Power.LimitW)
		}
	}
}

func TestApplyPowerManual(t *testing.T) {
	m := fake.New(2)
	cfg := newCfg()
	cfg.Power.Mode = "manual"
	cfg.Power.ManualLimits = map[int]uint32{0: 200, 1: 300}
	c := New(m, cfg)
	c.ApplyPowerOnce()
	s0, _ := m.Snapshot(0)
	s1, _ := m.Snapshot(1)
	if s0.Power.LimitW != 200 || s1.Power.LimitW != 300 {
		t.Errorf("got %d %d", s0.Power.LimitW, s1.Power.LimitW)
	}
}

func TestTickFanCurve(t *testing.T) {
	m := fake.New(1)
	c := New(m, newCfg())
	m.SetTemp(0, 60)
	c.Tick(true)
	s, _ := m.Snapshot(0)
	for _, f := range s.Fans {
		if f.SpeedPct != 70 {
			t.Errorf("fan %d got %d want 70", f.Index, f.SpeedPct)
		}
	}
}

func TestTickCriticalTemp(t *testing.T) {
	m := fake.New(1)
	c := New(m, newCfg())
	m.SetTemp(0, 95)
	c.Tick(true)
	s, _ := m.Snapshot(0)
	for _, f := range s.Fans {
		if f.SpeedPct != 100 {
			t.Errorf("expected 100 on critical, got %d", f.SpeedPct)
		}
	}
}

func TestUpdateFanSwapsCurve(t *testing.T) {
	m := fake.New(1)
	c := New(m, newCfg())
	m.SetTemp(0, 45)
	c.Tick(true)
	s, _ := m.Snapshot(0)
	if s.Fans[0].SpeedPct != 30 {
		t.Fatalf("initial speed=%d want 30", s.Fans[0].SpeedPct)
	}
	cfg := newCfg()
	cfg.Fan.Curve = []fancurve.Range{
		{MinTemp: 0, MaxTemp: 50, FanSpeed: 90, Hysteresis: 0},
		{MinTemp: 50, MaxTemp: 100, FanSpeed: 100, Hysteresis: 0},
	}
	c.UpdateFan(cfg)
	c.Tick(true)
	s, _ = m.Snapshot(0)
	if s.Fans[0].SpeedPct != 90 {
		t.Fatalf("after update speed=%d want 90", s.Fans[0].SpeedPct)
	}
}

func TestTickPerGPUCurve(t *testing.T) {
	m := fake.New(2)
	cfg := newCfg()
	cfg.Fan.CurvesPerGPU = map[int][]fancurve.Range{
		1: {
			{MinTemp: 0, MaxTemp: 100, FanSpeed: 55, Hysteresis: 0},
		},
	}
	c := New(m, cfg)
	m.SetTemp(0, 45)
	m.SetTemp(1, 45)
	c.Tick(true)
	s0, _ := m.Snapshot(0)
	s1, _ := m.Snapshot(1)
	if s0.Fans[0].SpeedPct != 30 {
		t.Errorf("gpu0 speed=%d want 30 (default curve)", s0.Fans[0].SpeedPct)
	}
	if s1.Fans[0].SpeedPct != 55 {
		t.Errorf("gpu1 speed=%d want 55 (per-gpu curve)", s1.Fans[0].SpeedPct)
	}
}

func TestRunEnableAtRuntime(t *testing.T) {
	m := fake.New(1)
	cfg := newCfg()
	cfg.Fan.Enabled = false
	c := New(m, cfg)
	m.SetTemp(0, 60)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		c.Run(ctx)
		close(done)
	}()

	if got := m.FanSpeed(0, 0); got == 70 {
		t.Fatalf("controller drove fans while disabled: %d", got)
	}

	c.UpdateFan(newCfg())
	waitFor(t, "fan to follow curve after enabling", func() bool { return m.FanSpeed(0, 0) == 70 })

	cancel()
	<-done
}

func TestRunDisableAtRuntimeRestoresAuto(t *testing.T) {
	m := fake.New(1)
	c := New(m, newCfg())
	m.SetTemp(0, 60)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		c.Run(ctx)
		close(done)
	}()

	waitFor(t, "fan under curve control", func() bool { return m.FanSpeed(0, 0) == 70 && !m.IsFanAuto(0, 0) })

	off := newCfg()
	off.Fan.Enabled = false
	c.UpdateFan(off)
	waitFor(t, "fans back to hardware auto", func() bool { return m.IsFanAuto(0, 0) && m.IsFanAuto(0, 1) })

	m.SetTemp(0, 85)
	time.Sleep(20 * time.Millisecond)
	if !m.IsFanAuto(0, 0) {
		t.Fatalf("disabled controller kept driving fans")
	}

	cancel()
	<-done
}

func TestRunResetsAutoOnShutdown(t *testing.T) {
	m := fake.New(1)
	c := New(m, newCfg())
	m.SetTemp(0, 95)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		c.Run(ctx)
		close(done)
	}()
	waitFor(t, "critical temp to pin fans", func() bool { return m.FanSpeed(0, 0) == 100 && !m.IsFanAuto(0, 0) })

	cancel()
	<-done
	for _, fi := range []int{0, 1} {
		if !m.IsFanAuto(0, fi) {
			t.Errorf("fan %d left in manual mode after shutdown", fi)
		}
	}
}

func TestTickZeroSpeedBandIsRemembered(t *testing.T) {
	m := fake.New(1)
	cfg := newCfg()
	cfg.Fan.Curve = []fancurve.Range{
		{MinTemp: 0, MaxTemp: 40, FanSpeed: 0, Hysteresis: 2},
		{MinTemp: 40, MaxTemp: 100, FanSpeed: 60, Hysteresis: 2},
	}
	c := New(m, cfg)

	m.SetTemp(0, 30)
	c.Tick(true)
	if got := m.FanSpeed(0, 0); got != 0 {
		t.Fatalf("low band speed=%d want 0", got)
	}
	if prev, ok := c.prev[0][0]; !ok || prev != 0 {
		t.Fatalf("prev not recorded for 0%% band: prev=%d ok=%v", prev, ok)
	}

	m.SetTemp(0, 45)
	c.Tick(false)
	if got := m.FanSpeed(0, 0); got != 60 {
		t.Fatalf("speed=%d want 60 after crossing hysteresis band", got)
	}
}

func TestTickDisabled(t *testing.T) {
	m := fake.New(1)
	cfg := newCfg()
	cfg.Fan.Enabled = false
	c := New(m, cfg)
	m.SetTemp(0, 60)
	c.Tick(true)
	s, _ := m.Snapshot(0)
	if s.Fans[0].SpeedPct == 70 {
		t.Errorf("disabled controller should not change speed")
	}
}
