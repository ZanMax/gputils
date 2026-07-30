package gpu_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/maxzanoga/gputils/internal/gpu"
	"github.com/maxzanoga/gputils/internal/gpu/fake"
)

func TestApplyPowerLimitsAllOrNothing(t *testing.T) {
	m := fake.New(3)
	before := []uint32{m.PowerLimit(0), m.PowerLimit(1), m.PowerLimit(2)}
	m.FailPowerAt(2)

	err := gpu.ApplyPowerLimits(m, map[int]uint32{0: 250, 1: 260, 2: 270})
	if err == nil {
		t.Fatal("expected an error")
	}
	var applyErr *gpu.ApplyError
	if !errors.As(err, &applyErr) {
		t.Fatalf("error %v is not an *ApplyError", err)
	}
	if applyErr.Index != 2 {
		t.Errorf("failing index=%d want 2", applyErr.Index)
	}
	if applyErr.RolledBack != 2 {
		t.Errorf("rolled back %d want 2", applyErr.RolledBack)
	}
	if applyErr.Restore != nil {
		t.Errorf("rollback reported failures: %v", applyErr.Restore)
	}
	if !strings.Contains(err.Error(), "gpu 2") {
		t.Errorf("error does not name the failing gpu: %s", err)
	}
	for i, want := range before {
		if got := m.PowerLimit(i); got != want {
			t.Errorf("gpu %d limit=%d want %d restored", i, got, want)
		}
	}
}

func TestApplyPowerLimitsSuccess(t *testing.T) {
	m := fake.New(2)
	if err := gpu.ApplyPowerLimits(m, map[int]uint32{0: 250, 1: 260}); err != nil {
		t.Fatal(err)
	}
	if m.PowerLimit(0) != 250 || m.PowerLimit(1) != 260 {
		t.Errorf("limits=%d,%d want 250,260", m.PowerLimit(0), m.PowerLimit(1))
	}
}

func TestApplyPowerLimitsRejectsBadIndex(t *testing.T) {
	m := fake.New(1)
	err := gpu.ApplyPowerLimits(m, map[int]uint32{5: 250})
	if !errors.Is(err, gpu.ErrInvalidIndex) {
		t.Fatalf("err=%v want ErrInvalidIndex", err)
	}
	if m.PowerLimit(0) != 300 {
		t.Errorf("gpu 0 was modified: %d", m.PowerLimit(0))
	}
}

func TestApplyFanSpeedsRestoresAutoOnFailure(t *testing.T) {
	m := fake.New(3)
	m.FailFanAt(2)

	err := gpu.ApplyFanSpeeds(m, []int{0, 1, 2}, 70)
	if err == nil {
		t.Fatal("expected an error")
	}
	var applyErr *gpu.ApplyError
	if !errors.As(err, &applyErr) {
		t.Fatalf("error %v is not an *ApplyError", err)
	}
	if applyErr.Index != 2 || applyErr.Fan != 0 {
		t.Errorf("failure reported at gpu %d fan %d, want gpu 2 fan 0", applyErr.Index, applyErr.Fan)
	}
	for i := 0; i < 2; i++ {
		for f := 0; f < 2; f++ {
			if !m.IsFanAuto(i, f) {
				t.Errorf("gpu %d fan %d not restored to auto", i, f)
			}
		}
	}
}

func TestApplyFanSpeedsRestoresPreviousSpeeds(t *testing.T) {
	m := fake.New(2)
	if err := gpu.ApplyFanSpeeds(m, []int{0, 1}, 45); err != nil {
		t.Fatal(err)
	}
	m.FailFanAt(1)

	if err := gpu.ApplyFanSpeeds(m, []int{0, 1}, 90); err == nil {
		t.Fatal("expected an error")
	}
	for f := 0; f < 2; f++ {
		if got := m.FanSpeed(0, f); got != 45 {
			t.Errorf("gpu 0 fan %d speed=%d want 45 restored", f, got)
		}
	}
}

func TestApplyFanSpeedsRejectsOutOfRange(t *testing.T) {
	m := fake.New(1)
	for _, speed := range []int{-1, 101} {
		if err := gpu.ApplyFanSpeeds(m, []int{0}, speed); err == nil {
			t.Errorf("speed %d accepted", speed)
		}
	}
	if got := m.FanSpeed(0, 0); got != 40 {
		t.Errorf("fan changed: %d", got)
	}
}

func TestApplyFanAutoSetsEveryFan(t *testing.T) {
	m := fake.New(2)
	if err := gpu.ApplyFanSpeeds(m, []int{0, 1}, 60); err != nil {
		t.Fatal(err)
	}
	if err := gpu.ApplyFanAuto(m, []int{0, 1}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		for f := 0; f < 2; f++ {
			if !m.IsFanAuto(i, f) {
				t.Errorf("gpu %d fan %d not in auto mode", i, f)
			}
		}
	}
}

func TestApplyFanSpeedsToFansSelectsFans(t *testing.T) {
	m := fake.New(1)
	if err := gpu.ApplyFanSpeedsToFans(m, 0, []int{1}, 85); err != nil {
		t.Fatal(err)
	}
	if got := m.FanSpeed(0, 1); got != 85 {
		t.Errorf("fan 1 speed=%d want 85", got)
	}
	if !m.IsFanAuto(0, 0) {
		t.Error("fan 0 should have been left alone")
	}
}

func TestApplyFanSpeedsToFansRejectsUnknownFan(t *testing.T) {
	m := fake.New(1)
	err := gpu.ApplyFanSpeedsToFans(m, 0, []int{7}, 50)
	if !errors.Is(err, gpu.ErrInvalidFan) {
		t.Fatalf("err=%v want ErrInvalidFan", err)
	}
}

func TestApplyFanAutoToFansRejectsBadGPU(t *testing.T) {
	m := fake.New(1)
	if err := gpu.ApplyFanAutoToFans(m, 4, []int{0}); !errors.Is(err, gpu.ErrInvalidIndex) {
		t.Fatalf("err=%v want ErrInvalidIndex", err)
	}
}
