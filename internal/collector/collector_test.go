package collector

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/maxzanoga/gputils/internal/gpu/fake"
	"github.com/maxzanoga/gputils/internal/storage"
)

func TestCollectorSampleAndCleanup(t *testing.T) {
	dir := t.TempDir()
	s, err := storage.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mgr := fake.New(2)
	c := New(mgr, s, 10*time.Millisecond, 24*time.Hour)

	if err := c.Sample(context.Background()); err != nil {
		t.Fatal(err)
	}
	res, err := s.Query(context.Background(), storage.QueryOptions{Metric: "temp_c", From: time.Now().Unix() - 60, To: time.Now().Unix() + 60, Step: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Series) != 2 {
		t.Fatalf("expected 2 series, got %d", len(res.Series))
	}
	c.Cleanup(context.Background())
}

func TestCollectorRunStops(t *testing.T) {
	dir := t.TempDir()
	s, err := storage.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mgr := fake.New(1)
	c := New(mgr, s, 5*time.Millisecond, 24*time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	time.Sleep(30 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("collector did not stop")
	}
}
