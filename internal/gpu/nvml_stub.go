//go:build !linux || !nvml

package gpu

import "errors"

func NewNVML() (Manager, error) {
	return nil, errors.New("gpu: NVML support not compiled in (build with -tags nvml on linux)")
}
