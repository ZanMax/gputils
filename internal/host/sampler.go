package host

import (
	"context"
	"os"
	"runtime"
	"sync"
	"time"
)

var Version = "dev"

type Sampler struct {
	mu        sync.RWMutex
	prev      cpuTimes
	cur       cpuTimes
	cpuPct    float64
	dynamic   dynamicInfo
	startedAt time.Time
	pid       int

	static Info
}

func New() *Sampler {
	s := &Sampler{startedAt: time.Now(), pid: os.Getpid(), static: readStaticInfo()}
	s.prev = readCPUStat()
	s.dynamic = readDynamicInfo()
	return s
}

func (s *Sampler) Run(ctx context.Context) {
	t := time.NewTicker(1 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			cur := readCPUStat()
			dyn := readDynamicInfo()
			s.mu.Lock()
			s.cpuPct = cpuUsageDelta(s.prev, cur)
			s.prev = cur
			s.cur = cur
			s.dynamic = dyn
			s.mu.Unlock()
		}
	}
}

func (s *Sampler) Info() Info {
	s.mu.RLock()
	info := s.static
	dyn := s.dynamic
	info.CPU.UsagePct = round1(s.cpuPct)
	started := s.startedAt
	pid := s.pid
	s.mu.RUnlock()

	info.UptimeSeconds = dyn.uptimeSeconds
	info.BootTime = dyn.bootTime
	info.LoadAvg = dyn.loadAvg
	info.Memory = dyn.memory
	info.Disk = dyn.disk

	info.Process.PID = pid
	info.Process.StartedAt = started.Unix()
	info.Process.UptimeSeconds = int64(time.Since(started).Seconds())
	info.Process.GoVersion = runtime.Version()
	info.Process.GputilsVersion = Version
	return info
}

func round1(v float64) float64 {
	return float64(int64(v*10+0.5)) / 10
}
