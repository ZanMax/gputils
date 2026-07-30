package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/maxzanoga/gputils/internal/gpu"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func sample(idx, temp, util int, ts int64) gpu.Snapshot {
	return gpu.Snapshot{
		Index: idx, UUID: "u", Name: "GPU",
		Stats: gpu.Stats{UtilGPUPct: util, TempC: temp, MemTotalMB: 24576, MemUsedMB: 1024},
		Power: gpu.PowerInfo{LimitW: 300, UsageW: 150, MinLimitW: 100, MaxLimitW: 400},
		Fans:  []gpu.FanInfo{{Index: 0, SpeedPct: 40}, {Index: 1, SpeedPct: 50}},
	}
}

func TestInsertAndQuery(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Now().Unix()
	for i := int64(0); i < 10; i++ {
		ts := now - 600 + i*10
		if err := s.Insert(ctx, ts, []gpu.Snapshot{sample(0, 50+int(i), int(i)*10, ts), sample(1, 40, 5, ts)}); err != nil {
			t.Fatal(err)
		}
	}
	res, err := s.Query(ctx, QueryOptions{Metric: "temp_c", From: now - 700, To: now + 10, Step: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Series) != 2 {
		t.Fatalf("got %d series", len(res.Series))
	}
	var gpu0 *Series
	for i := range res.Series {
		if res.Series[i].GPU == 0 {
			gpu0 = &res.Series[i]
		}
	}
	if gpu0 == nil || len(gpu0.Points) != 10 {
		t.Fatalf("gpu0 points=%v", gpu0)
	}
	if gpu0.Name != "GPU" {
		t.Errorf("name missing: %q", gpu0.Name)
	}
}

func TestQueryClampsStepToAutoStep(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Now().Unix()
	if err := s.Insert(ctx, now, []gpu.Snapshot{sample(0, 50, 10, now)}); err != nil {
		t.Fatal(err)
	}
	span := int64(7 * 24 * 60 * 60)
	res, err := s.Query(ctx, QueryOptions{Metric: "temp_c", From: now - span, To: now, Step: 1})
	if err != nil {
		t.Fatal(err)
	}
	if want := AutoStep(span); res.Step < want {
		t.Errorf("step=%d, want at least %d", res.Step, want)
	}
	if buckets := span / res.Step; buckets > MaxPointsPerSeries {
		t.Errorf("step=%d yields %d buckets, want at most %d", res.Step, buckets, MaxPointsPerSeries)
	}
}

func TestQueryCapsPointsPerSeries(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Now().Unix()
	span := int64(400 * 24 * 60 * 60)
	res, err := s.Query(ctx, QueryOptions{Metric: "temp_c", From: now - span, To: now, Step: 10})
	if err != nil {
		t.Fatal(err)
	}
	if buckets := span / res.Step; buckets > MaxPointsPerSeries {
		t.Errorf("step=%d yields %d buckets, want at most %d", res.Step, buckets, MaxPointsPerSeries)
	}
}

func TestQueryNamesResolvedWithinWindow(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Now().Unix()
	old := sample(0, 50, 10, now-10000)
	old.Name = "OldGPU"
	if err := s.Insert(ctx, now-10000, []gpu.Snapshot{old}); err != nil {
		t.Fatal(err)
	}
	recent := sample(0, 55, 20, now-30)
	recent.Name = "NewGPU"
	if err := s.Insert(ctx, now-30, []gpu.Snapshot{recent}); err != nil {
		t.Fatal(err)
	}

	res, err := s.Query(ctx, QueryOptions{Metric: "temp_c", From: now - 300, To: now, Step: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Series) != 1 {
		t.Fatalf("series=%d want 1", len(res.Series))
	}
	if res.Series[0].Name != "NewGPU" {
		t.Errorf("name=%q want NewGPU", res.Series[0].Name)
	}
}

func TestQueryBadMetric(t *testing.T) {
	s := newStore(t)
	_, err := s.Query(context.Background(), QueryOptions{Metric: "nope"})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestQueryFilterByGPU(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Now().Unix()
	s.Insert(ctx, now, []gpu.Snapshot{sample(0, 50, 10, now), sample(1, 60, 20, now)})
	one := 1
	res, err := s.Query(ctx, QueryOptions{Metric: "util_gpu", GPU: &one, From: now - 60, To: now + 60, Step: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Series) != 1 || res.Series[0].GPU != 1 {
		t.Fatalf("filter failed: %+v", res.Series)
	}
}

func TestCleanup(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Now().Unix()
	old := now - 86400*10
	s.Insert(ctx, old, []gpu.Snapshot{sample(0, 40, 5, old)})
	s.Insert(ctx, now, []gpu.Snapshot{sample(0, 41, 6, now)})
	deleted, err := s.Cleanup(ctx, now-86400*7)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 1 {
		t.Errorf("deleted=%d want 1", deleted)
	}
	res, _ := s.Query(ctx, QueryOptions{Metric: "temp_c", From: old - 60, To: now + 60, Step: 10})
	total := 0
	for _, ser := range res.Series {
		total += len(ser.Points)
	}
	if total != 1 {
		t.Errorf("points remaining=%d", total)
	}
}

func TestFanAverage(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Now().Unix()
	snap := sample(0, 50, 10, now)
	snap.Fans = []gpu.FanInfo{{SpeedPct: 30}, {SpeedPct: 50}, {SpeedPct: 70}}
	s.Insert(ctx, now, []gpu.Snapshot{snap})
	res, _ := s.Query(ctx, QueryOptions{Metric: "fan_avg_pct", From: now - 60, To: now + 60, Step: 10})
	if len(res.Series) != 1 || res.Series[0].Points[0].Value != 50 {
		t.Errorf("fan avg=%+v", res.Series)
	}
}

func TestAutoStep(t *testing.T) {
	cases := []struct {
		r    int64
		want int64
	}{
		{600, 10},
		{3000, 30},
		{20000, 120},
		{80000, 300},
		{700000, 1800},
	}
	for _, c := range cases {
		if got := AutoStep(c.r); got != c.want {
			t.Errorf("AutoStep(%d)=%d want %d", c.r, got, c.want)
		}
	}
}
