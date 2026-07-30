package fake

import (
	"errors"
	"sync"

	"github.com/maxzanoga/gputils/internal/gpu"
)

var ErrShutdown = errors.New("fake: manager already shut down")

type Device struct {
	Name    string
	UUID    string
	Power   gpu.PowerInfo
	Fans    []gpu.FanInfo
	Stats   gpu.Stats
	FanAuto []bool
	PCI     gpu.PCIInfo
}

type Manager struct {
	mu             sync.Mutex
	Devices        []*Device
	shutdown       bool
	usedAfterStop  bool
	failPowerIndex int
	failFanIndex   int
}

func New(n int) *Manager {
	m := &Manager{failPowerIndex: -1, failFanIndex: -1}
	for i := 0; i < n; i++ {
		d := &Device{
			Name: "FakeGPU",
			UUID: "fake-uuid",
			Power: gpu.PowerInfo{
				Supported: true,
				LimitW:    300,
				MinLimitW: 100,
				MaxLimitW: 450,
				UsageW:    150,
			},
			Fans:    []gpu.FanInfo{{Index: 0, SpeedPct: 40}, {Index: 1, SpeedPct: 40}},
			PCI:     gpu.PCIInfo{Gen: 4, Width: 16, MaxGen: 4, MaxWidth: 16},
			FanAuto: []bool{true, true},
			Stats: gpu.Stats{
				UtilGPUPct: 25,
				UtilMemPct: 10,
				MemUsedMB:  2048,
				MemTotalMB: 24576,
				TempC:      55,
			},
		}
		m.Devices = append(m.Devices, d)
	}
	return m
}

func (m *Manager) Count() int { return len(m.Devices) }

func (m *Manager) Snapshot(index int) (gpu.Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkLive(); err != nil {
		return gpu.Snapshot{}, err
	}
	if index < 0 || index >= len(m.Devices) {
		return gpu.Snapshot{}, gpu.ErrInvalidIndex
	}
	d := m.Devices[index]
	fans := make([]gpu.FanInfo, len(d.Fans))
	copy(fans, d.Fans)
	for i := range fans {
		if i < len(d.FanAuto) {
			fans[i].Auto = d.FanAuto[i]
		}
	}
	return gpu.Snapshot{
		Index: index,
		Name:  d.Name,
		UUID:  d.UUID,
		Stats: d.Stats,
		Power: d.Power,
		Fans:  fans,
		PCI:   d.PCI,
	}, nil
}

func (m *Manager) SnapshotAll() ([]gpu.Snapshot, error) {
	out := make([]gpu.Snapshot, 0, len(m.Devices))
	for i := range m.Devices {
		s, err := m.Snapshot(i)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func (m *Manager) SetPowerLimit(index int, watts uint32) (gpu.PowerInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkLive(); err != nil {
		return gpu.PowerInfo{}, err
	}
	if index < 0 || index >= len(m.Devices) {
		return gpu.PowerInfo{}, gpu.ErrInvalidIndex
	}
	if index == m.failPowerIndex {
		return gpu.PowerInfo{}, gpu.ErrUnsupported
	}
	d := m.Devices[index]
	if !d.Power.Supported {
		return gpu.PowerInfo{}, gpu.ErrUnsupported
	}
	clamped := watts
	if clamped < d.Power.MinLimitW {
		clamped = d.Power.MinLimitW
	}
	if clamped > d.Power.MaxLimitW {
		clamped = d.Power.MaxLimitW
	}
	d.Power.LimitW = clamped
	return d.Power, nil
}

func (m *Manager) SetFanSpeed(index, fanIndex, speedPct int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkLive(); err != nil {
		return err
	}
	if index < 0 || index >= len(m.Devices) {
		return gpu.ErrInvalidIndex
	}
	if index == m.failFanIndex {
		return gpu.ErrUnsupported
	}
	d := m.Devices[index]
	if fanIndex < 0 || fanIndex >= len(d.Fans) {
		return gpu.ErrInvalidFan
	}
	if speedPct < 0 {
		speedPct = 0
	}
	if speedPct > 100 {
		speedPct = 100
	}
	d.Fans[fanIndex].SpeedPct = speedPct
	d.FanAuto[fanIndex] = false
	return nil
}

func (m *Manager) SetFanAuto(index, fanIndex int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkLive(); err != nil {
		return err
	}
	if index < 0 || index >= len(m.Devices) {
		return gpu.ErrInvalidIndex
	}
	d := m.Devices[index]
	if fanIndex < 0 || fanIndex >= len(d.Fans) {
		return gpu.ErrInvalidFan
	}
	d.FanAuto[fanIndex] = true
	return nil
}

func (m *Manager) Shutdown() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.shutdown = true
	return nil
}

func (m *Manager) checkLive() error {
	if m.shutdown {
		m.usedAfterStop = true
		return ErrShutdown
	}
	return nil
}

func (m *Manager) UsedAfterShutdown() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.usedAfterStop
}

func (m *Manager) IsFanAuto(index, fanIndex int) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if index < 0 || index >= len(m.Devices) {
		return false
	}
	d := m.Devices[index]
	if fanIndex < 0 || fanIndex >= len(d.FanAuto) {
		return false
	}
	return d.FanAuto[fanIndex]
}

func (m *Manager) FanSpeed(index, fanIndex int) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if index < 0 || index >= len(m.Devices) {
		return -1
	}
	d := m.Devices[index]
	if fanIndex < 0 || fanIndex >= len(d.Fans) {
		return -1
	}
	return d.Fans[fanIndex].SpeedPct
}

func (m *Manager) PowerLimit(index int) uint32 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if index < 0 || index >= len(m.Devices) {
		return 0
	}
	return m.Devices[index].Power.LimitW
}

func (m *Manager) FailPowerAt(index int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failPowerIndex = index
}

func (m *Manager) FailFanAt(index int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failFanIndex = index
}

func (m *Manager) SetTemp(index, temp int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Devices[index].Stats.TempC = temp
}
