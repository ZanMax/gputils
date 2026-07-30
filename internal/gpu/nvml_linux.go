//go:build linux && nvml

package gpu

import (
	"fmt"

	"github.com/NVIDIA/go-nvml/pkg/nvml"
)

type nvmlManager struct {
	count    int
	fanCount []int
}

func NewNVML() (Manager, error) {
	if ret := nvml.Init(); ret != nvml.SUCCESS {
		return nil, fmt.Errorf("nvml init: %v", nvml.ErrorString(ret))
	}
	count, ret := nvml.DeviceGetCount()
	if ret != nvml.SUCCESS {
		nvml.Shutdown()
		return nil, fmt.Errorf("nvml device count: %v", nvml.ErrorString(ret))
	}
	m := &nvmlManager{count: count, fanCount: make([]int, count)}
	for i := 0; i < count; i++ {
		dev, ret := nvml.DeviceGetHandleByIndex(i)
		if ret != nvml.SUCCESS {
			continue
		}
		n, ret := nvml.DeviceGetNumFans(dev)
		if ret == nvml.SUCCESS {
			m.fanCount[i] = n
		}
	}
	return m, nil
}

func (m *nvmlManager) Count() int { return m.count }

func (m *nvmlManager) Shutdown() error {
	if ret := nvml.Shutdown(); ret != nvml.SUCCESS {
		return fmt.Errorf("nvml shutdown: %v", nvml.ErrorString(ret))
	}
	return nil
}

func (m *nvmlManager) device(index int) (nvml.Device, error) {
	if index < 0 || index >= m.count {
		return nil, ErrInvalidIndex
	}
	dev, ret := nvml.DeviceGetHandleByIndex(index)
	if ret != nvml.SUCCESS {
		return nil, fmt.Errorf("get handle %d: %v", index, nvml.ErrorString(ret))
	}
	return dev, nil
}

func (m *nvmlManager) Snapshot(index int) (Snapshot, error) {
	dev, err := m.device(index)
	if err != nil {
		return Snapshot{}, err
	}
	snap := Snapshot{Index: index}
	if name, ret := nvml.DeviceGetName(dev); ret == nvml.SUCCESS {
		snap.Name = name
	}
	if uuid, ret := nvml.DeviceGetUUID(dev); ret == nvml.SUCCESS {
		snap.UUID = uuid
	}
	if util, ret := nvml.DeviceGetUtilizationRates(dev); ret == nvml.SUCCESS {
		snap.Stats.UtilGPUPct = int(util.Gpu)
		snap.Stats.UtilMemPct = int(util.Memory)
	}
	if mem, ret := nvml.DeviceGetMemoryInfo(dev); ret == nvml.SUCCESS {
		snap.Stats.MemUsedMB = mem.Used / (1024 * 1024)
		snap.Stats.MemTotalMB = mem.Total / (1024 * 1024)
	}
	if temp, ret := nvml.DeviceGetTemperature(dev, nvml.TEMPERATURE_GPU); ret == nvml.SUCCESS {
		snap.Stats.TempC = int(temp)
	}
	snap.Power = readPower(dev)
	snap.PCI = readPCI(dev)
	for f := 0; f < m.fanCount[index]; f++ {
		fi := FanInfo{Index: f}
		if s, ret := nvml.DeviceGetFanSpeed_v2(dev, f); ret == nvml.SUCCESS {
			fi.SpeedPct = int(s)
		} else if s, ret := nvml.DeviceGetFanSpeed(dev); ret == nvml.SUCCESS && f == 0 {
			fi.SpeedPct = int(s)
		}
		if policy, ret := nvml.DeviceGetFanControlPolicy_v2(dev, f); ret == nvml.SUCCESS {
			fi.Auto = policy != nvml.FAN_POLICY_MANUAL
		}
		snap.Fans = append(snap.Fans, fi)
	}
	return snap, nil
}

func readPCI(dev nvml.Device) PCIInfo {
	var p PCIInfo
	if g, ret := nvml.DeviceGetCurrPcieLinkGeneration(dev); ret == nvml.SUCCESS {
		p.Gen = int(g)
	}
	if w, ret := nvml.DeviceGetCurrPcieLinkWidth(dev); ret == nvml.SUCCESS {
		p.Width = int(w)
	}
	if g, ret := nvml.DeviceGetMaxPcieLinkGeneration(dev); ret == nvml.SUCCESS {
		p.MaxGen = int(g)
	}
	if w, ret := nvml.DeviceGetMaxPcieLinkWidth(dev); ret == nvml.SUCCESS {
		p.MaxWidth = int(w)
	}
	return p
}

func readPower(dev nvml.Device) PowerInfo {
	var p PowerInfo
	mode, ret := nvml.DeviceGetPowerManagementMode(dev)
	if ret != nvml.SUCCESS {
		return p
	}
	p.Supported = mode == nvml.FEATURE_ENABLED
	if !p.Supported {
		return p
	}
	if cur, ret := nvml.DeviceGetPowerManagementLimit(dev); ret == nvml.SUCCESS {
		p.LimitW = cur / 1000
	}
	if mn, mx, ret := nvml.DeviceGetPowerManagementLimitConstraints(dev); ret == nvml.SUCCESS {
		p.MinLimitW = mn / 1000
		p.MaxLimitW = mx / 1000
	}
	if u, ret := nvml.DeviceGetPowerUsage(dev); ret == nvml.SUCCESS {
		p.UsageW = u / 1000
	}
	return p
}

func (m *nvmlManager) SnapshotAll() ([]Snapshot, error) {
	out := make([]Snapshot, 0, m.count)
	for i := 0; i < m.count; i++ {
		s, err := m.Snapshot(i)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func (m *nvmlManager) SetPowerLimit(index int, watts uint32) (PowerInfo, error) {
	dev, err := m.device(index)
	if err != nil {
		return PowerInfo{}, err
	}
	mode, ret := nvml.DeviceGetPowerManagementMode(dev)
	if ret != nvml.SUCCESS || mode != nvml.FEATURE_ENABLED {
		return PowerInfo{}, ErrUnsupported
	}
	mn, mx, ret := nvml.DeviceGetPowerManagementLimitConstraints(dev)
	if ret != nvml.SUCCESS {
		return PowerInfo{}, fmt.Errorf("constraints: %v", nvml.ErrorString(ret))
	}
	mw := watts * 1000
	if mw < mn {
		mw = mn
	}
	if mw > mx {
		mw = mx
	}
	if ret := nvml.DeviceSetPowerManagementLimit(dev, mw); ret != nvml.SUCCESS {
		return PowerInfo{}, fmt.Errorf("set power: %v", nvml.ErrorString(ret))
	}
	return readPower(dev), nil
}

func (m *nvmlManager) SetFanSpeed(index, fanIndex, speedPct int) error {
	dev, err := m.device(index)
	if err != nil {
		return err
	}
	if fanIndex < 0 || fanIndex >= m.fanCount[index] {
		return ErrInvalidFan
	}
	if speedPct < 0 {
		speedPct = 0
	}
	if speedPct > 100 {
		speedPct = 100
	}
	if ret := nvml.DeviceSetFanControlPolicy(dev, fanIndex, nvml.FAN_POLICY_MANUAL); ret != nvml.SUCCESS && ret != nvml.ERROR_NOT_SUPPORTED {
		return fmt.Errorf("manual policy: %v", nvml.ErrorString(ret))
	}
	if ret := nvml.DeviceSetFanSpeed_v2(dev, fanIndex, speedPct); ret != nvml.SUCCESS {
		return fmt.Errorf("set fan: %v", nvml.ErrorString(ret))
	}
	return nil
}

func (m *nvmlManager) SetFanAuto(index, fanIndex int) error {
	dev, err := m.device(index)
	if err != nil {
		return err
	}
	if fanIndex < 0 || fanIndex >= m.fanCount[index] {
		return ErrInvalidFan
	}
	if ret := nvml.DeviceSetFanControlPolicy(dev, fanIndex, nvml.FAN_POLICY_TEMPERATURE_CONTINOUS_SW); ret != nvml.SUCCESS {
		return fmt.Errorf("auto policy: %v", nvml.ErrorString(ret))
	}
	return nil
}

func (m *nvmlManager) FanCount(index int) int {
	if index < 0 || index >= m.count {
		return 0
	}
	return m.fanCount[index]
}
