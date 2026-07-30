package controller

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/maxzanoga/gputils/internal/config"
	"github.com/maxzanoga/gputils/internal/fancurve"
	"github.com/maxzanoga/gputils/internal/gpu"
)

const defaultInterval = 5 * time.Second

type Controller struct {
	mgr gpu.Manager

	mu           sync.Mutex
	cfg          *config.Config
	enabled      bool
	defaultCurve []fancurve.Range
	perGPU       map[int][]fancurve.Range
	criticalTemp int
	interval     time.Duration
	prev         map[int]map[int]int

	reload chan struct{}
}

func New(mgr gpu.Manager, cfg *config.Config) *Controller {
	c := &Controller{
		mgr:    mgr,
		prev:   make(map[int]map[int]int),
		reload: make(chan struct{}, 1),
	}
	c.loadFromConfig(cfg)
	return c
}

func (c *Controller) loadFromConfig(cfg *config.Config) {
	c.cfg = cfg
	c.enabled = cfg.Fan.Enabled
	c.defaultCurve = append([]fancurve.Range(nil), cfg.Fan.Curve...)
	c.perGPU = make(map[int][]fancurve.Range, len(cfg.Fan.CurvesPerGPU))
	for idx, curve := range cfg.Fan.CurvesPerGPU {
		c.perGPU[idx] = append([]fancurve.Range(nil), curve...)
	}
	c.criticalTemp = cfg.Fan.CriticalTempCelsius
	c.interval = time.Duration(cfg.Fan.UpdateIntervalSeconds) * time.Second
	if c.interval <= 0 {
		c.interval = defaultInterval
	}
}

func (c *Controller) Enabled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.enabled
}

func (c *Controller) curveFor(idx int) []fancurve.Range {
	if curve, ok := c.perGPU[idx]; ok && len(curve) > 0 {
		return curve
	}
	return c.defaultCurve
}

func (c *Controller) UpdateFan(cfg *config.Config) {
	c.mu.Lock()
	c.loadFromConfig(cfg)
	c.mu.Unlock()
	select {
	case c.reload <- struct{}{}:
	default:
	}
	log.Printf("controller: fan config reloaded (interval=%s, per_gpu=%d)", c.interval, len(c.perGPU))
}

func SeedManualLimits(cfg *config.Config, mgr gpu.Manager) error {
	prevMode := cfg.Power.Mode
	if cfg.Power.ManualLimits == nil {
		cfg.Power.ManualLimits = map[int]uint32{}
	}
	for i := 0; i < mgr.Count(); i++ {
		if _, ok := cfg.Power.ManualLimits[i]; ok {
			continue
		}
		if prevMode == "all" && cfg.Power.LimitWatts > 0 {
			cfg.Power.ManualLimits[i] = cfg.Power.LimitWatts
			continue
		}
		snap, err := mgr.Snapshot(i)
		if err != nil {
			return err
		}
		if snap.Power.Supported && snap.Power.LimitW > 0 {
			cfg.Power.ManualLimits[i] = snap.Power.LimitW
		}
	}
	cfg.Power.Mode = "manual"
	return nil
}

func (c *Controller) ApplyPowerFromConfig(cfg *config.Config) {
	if cfg.Power.Mode == "" || cfg.Power.Mode == "off" {
		return
	}
	count := c.mgr.Count()
	switch cfg.Power.Mode {
	case "all":
		for i := 0; i < count; i++ {
			if _, err := c.mgr.SetPowerLimit(i, cfg.Power.LimitWatts); err != nil {
				log.Printf("controller: set power gpu=%d: %v", i, err)
			}
		}
	case "manual":
		for idx, w := range cfg.Power.ManualLimits {
			if idx < 0 || idx >= count {
				log.Printf("controller: manual limit invalid gpu=%d", idx)
				continue
			}
			if _, err := c.mgr.SetPowerLimit(idx, w); err != nil {
				log.Printf("controller: set power gpu=%d: %v", idx, err)
			}
		}
	}
}

func (c *Controller) ApplyPowerOnce() {
	c.mu.Lock()
	cfg := c.cfg
	c.mu.Unlock()
	c.ApplyPowerFromConfig(cfg)
}

func (c *Controller) Tick(force bool) {
	c.mu.Lock()
	enabled := c.enabled
	critical := c.criticalTemp
	c.mu.Unlock()
	if !enabled {
		return
	}
	snaps, err := c.mgr.SnapshotAll()
	if err != nil {
		log.Printf("controller: snapshot: %v", err)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range snaps {
		if _, ok := c.prev[s.Index]; !ok {
			c.prev[s.Index] = make(map[int]int)
		}
		if s.Stats.TempC >= critical {
			log.Printf("CRITICAL: gpu=%d temp=%d°C exceeds %d°C, max fans", s.Index, s.Stats.TempC, critical)
			for _, f := range s.Fans {
				if err := c.mgr.SetFanSpeed(s.Index, f.Index, 100); err != nil {
					log.Printf("controller: critical set fan: %v", err)
				}
				c.prev[s.Index][f.Index] = 100
			}
			continue
		}
		curve := c.curveFor(s.Index)
		for _, f := range s.Fans {
			prev, seen := c.prev[s.Index][f.Index]
			if !seen {
				prev = f.SpeedPct
			}
			next := fancurve.SpeedFor(s.Stats.TempC, prev, curve)
			if force || !seen || next != prev {
				if err := c.mgr.SetFanSpeed(s.Index, f.Index, next); err != nil {
					log.Printf("controller: set fan gpu=%d fan=%d: %v", s.Index, f.Index, err)
					continue
				}
			}
			c.prev[s.Index][f.Index] = next
		}
	}
}

func (c *Controller) Run(ctx context.Context) {
	c.mu.Lock()
	enabled := c.enabled
	interval := c.interval
	c.mu.Unlock()
	c.Tick(true)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			if enabled {
				c.resetAuto()
			}
			return
		case <-c.reload:
			c.mu.Lock()
			interval = c.interval
			next := c.enabled
			c.mu.Unlock()
			t.Reset(interval)
			if enabled && !next {
				c.resetAuto()
			}
			enabled = next
			c.Tick(true)
		case <-t.C:
			c.Tick(false)
		}
	}
}

func (c *Controller) resetAuto() {
	c.mu.Lock()
	c.prev = make(map[int]map[int]int)
	c.mu.Unlock()
	count := c.mgr.Count()
	for i := 0; i < count; i++ {
		s, err := c.mgr.Snapshot(i)
		if err != nil {
			continue
		}
		for _, f := range s.Fans {
			if err := c.mgr.SetFanAuto(i, f.Index); err != nil {
				log.Printf("controller: reset auto: %v", err)
			}
		}
	}
}
