package gpu

import "errors"

var (
	ErrInvalidIndex    = errors.New("gpu: invalid device index")
	ErrInvalidFan      = errors.New("gpu: invalid fan index")
	ErrUnsupported     = errors.New("gpu: operation unsupported on this device")
	ErrPowerOutOfRange = errors.New("gpu: power limit out of range")
)

type Manager interface {
	Count() int
	Snapshot(index int) (Snapshot, error)
	SnapshotAll() ([]Snapshot, error)

	SetPowerLimit(index int, watts uint32) (PowerInfo, error)

	SetFanSpeed(index, fanIndex, speedPct int) error
	SetFanAuto(index, fanIndex int) error

	Shutdown() error
}
