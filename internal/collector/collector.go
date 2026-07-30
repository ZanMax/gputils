package collector

import (
	"context"
	"log"
	"time"

	"github.com/maxzanoga/gputils/internal/gpu"
	"github.com/maxzanoga/gputils/internal/storage"
)

type Collector struct {
	mgr       gpu.Manager
	store     *storage.Store
	interval  time.Duration
	retention time.Duration
}

func New(mgr gpu.Manager, store *storage.Store, interval, retention time.Duration) *Collector {
	return &Collector{mgr: mgr, store: store, interval: interval, retention: retention}
}

func (c *Collector) Sample(ctx context.Context) error {
	snaps, err := c.mgr.SnapshotAll()
	if err != nil {
		return err
	}
	return c.store.Insert(ctx, time.Now().Unix(), snaps)
}

func (c *Collector) Cleanup(ctx context.Context) {
	cutoff := time.Now().Add(-c.retention).Unix()
	if n, err := c.store.Cleanup(ctx, cutoff); err != nil {
		log.Printf("collector: cleanup: %v", err)
	} else if n > 0 {
		log.Printf("collector: cleaned %d samples older than %s", n, c.retention)
	}
}

func (c *Collector) Run(ctx context.Context) {
	log.Printf("collector: start (interval=%s, retention=%s)", c.interval, c.retention)
	if err := c.Sample(ctx); err != nil {
		log.Printf("collector: initial sample: %v", err)
	}
	c.Cleanup(ctx)

	sampleTick := time.NewTicker(c.interval)
	cleanupTick := time.NewTicker(time.Hour)
	defer sampleTick.Stop()
	defer cleanupTick.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Printf("collector: stop")
			return
		case <-sampleTick.C:
			if err := c.Sample(ctx); err != nil {
				log.Printf("collector: sample: %v", err)
			}
		case <-cleanupTick.C:
			c.Cleanup(ctx)
		}
	}
}
