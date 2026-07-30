package gpu

import (
	"fmt"
	"sort"
	"strings"
)

type fanState struct {
	gpu      int
	fan      int
	speedPct int
	auto     bool
}

type ApplyError struct {
	Index      int
	Fan        int
	Err        error
	RolledBack int
	Restore    error
}

func (e *ApplyError) Error() string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("gpu %d", e.Index))
	if e.Fan >= 0 {
		b.WriteString(fmt.Sprintf(" fan %d", e.Fan))
	}
	b.WriteString(": ")
	b.WriteString(e.Err.Error())
	if e.RolledBack > 0 {
		b.WriteString(fmt.Sprintf(" (rolled back %d earlier change(s))", e.RolledBack))
	}
	if e.Restore != nil {
		b.WriteString(fmt.Sprintf(" (rollback incomplete: %v)", e.Restore))
	}
	return b.String()
}

func (e *ApplyError) Unwrap() error { return e.Err }

func sortedIndexes(limits map[int]uint32) []int {
	out := make([]int, 0, len(limits))
	for i := range limits {
		out = append(out, i)
	}
	sort.Ints(out)
	return out
}

func ApplyPowerLimits(mgr Manager, limits map[int]uint32) error {
	idxs := sortedIndexes(limits)
	count := mgr.Count()
	prior := make(map[int]uint32, len(idxs))
	for _, i := range idxs {
		if i < 0 || i >= count {
			return &ApplyError{Index: i, Fan: -1, Err: ErrInvalidIndex}
		}
		snap, err := mgr.Snapshot(i)
		if err != nil {
			return &ApplyError{Index: i, Fan: -1, Err: err}
		}
		prior[i] = snap.Power.LimitW
	}

	applied := make([]int, 0, len(idxs))
	for _, i := range idxs {
		if _, err := mgr.SetPowerLimit(i, limits[i]); err != nil {
			restore := restorePower(mgr, prior, applied)
			return &ApplyError{Index: i, Fan: -1, Err: err, RolledBack: len(applied), Restore: restore}
		}
		applied = append(applied, i)
	}
	return nil
}

func restorePower(mgr Manager, prior map[int]uint32, applied []int) error {
	var failures []string
	for _, i := range applied {
		if _, err := mgr.SetPowerLimit(i, prior[i]); err != nil {
			failures = append(failures, fmt.Sprintf("gpu %d: %v", i, err))
		}
	}
	if len(failures) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(failures, "; "))
}

func readFanStates(mgr Manager, idxs []int) ([]fanState, error) {
	count := mgr.Count()
	var out []fanState
	for _, i := range idxs {
		if i < 0 || i >= count {
			return nil, &ApplyError{Index: i, Fan: -1, Err: ErrInvalidIndex}
		}
		snap, err := mgr.Snapshot(i)
		if err != nil {
			return nil, &ApplyError{Index: i, Fan: -1, Err: err}
		}
		for _, f := range snap.Fans {
			out = append(out, fanState{gpu: i, fan: f.Index, speedPct: f.SpeedPct, auto: f.Auto})
		}
	}
	return out, nil
}

func restoreFans(mgr Manager, applied []fanState) error {
	var failures []string
	for _, st := range applied {
		var err error
		if st.auto {
			err = mgr.SetFanAuto(st.gpu, st.fan)
		} else {
			err = mgr.SetFanSpeed(st.gpu, st.fan, st.speedPct)
		}
		if err != nil {
			failures = append(failures, fmt.Sprintf("gpu %d fan %d: %v", st.gpu, st.fan, err))
		}
	}
	if len(failures) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(failures, "; "))
}

func applyFanStates(mgr Manager, states []fanState, set func(gpu, fan int) error) error {
	applied := make([]fanState, 0, len(states))
	for _, st := range states {
		if err := set(st.gpu, st.fan); err != nil {
			restore := restoreFans(mgr, applied)
			return &ApplyError{Index: st.gpu, Fan: st.fan, Err: err, RolledBack: len(applied), Restore: restore}
		}
		applied = append(applied, st)
	}
	return nil
}

func applyFans(mgr Manager, idxs []int, set func(gpu, fan int) error) error {
	states, err := readFanStates(mgr, idxs)
	if err != nil {
		return err
	}
	return applyFanStates(mgr, states, set)
}

func ApplyFanSpeeds(mgr Manager, idxs []int, speedPct int) error {
	if speedPct < 0 || speedPct > 100 {
		return fmt.Errorf("gpu: fan speed %d out of range 0..100", speedPct)
	}
	return applyFans(mgr, idxs, func(g, f int) error { return mgr.SetFanSpeed(g, f, speedPct) })
}

func ApplyFanAuto(mgr Manager, idxs []int) error {
	return applyFans(mgr, idxs, func(g, f int) error { return mgr.SetFanAuto(g, f) })
}

func ApplyFanSpeedsToFans(mgr Manager, index int, fans []int, speedPct int) error {
	if speedPct < 0 || speedPct > 100 {
		return fmt.Errorf("gpu: fan speed %d out of range 0..100", speedPct)
	}
	return applySelectedFans(mgr, index, fans, func(g, f int) error { return mgr.SetFanSpeed(g, f, speedPct) })
}

func ApplyFanAutoToFans(mgr Manager, index int, fans []int) error {
	return applySelectedFans(mgr, index, fans, func(g, f int) error { return mgr.SetFanAuto(g, f) })
}

func applySelectedFans(mgr Manager, index int, fans []int, set func(gpu, fan int) error) error {
	all, err := readFanStates(mgr, []int{index})
	if err != nil {
		return err
	}
	byIndex := make(map[int]fanState, len(all))
	for _, st := range all {
		byIndex[st.fan] = st
	}
	states := make([]fanState, 0, len(fans))
	for _, f := range fans {
		st, ok := byIndex[f]
		if !ok {
			return &ApplyError{Index: index, Fan: f, Err: ErrInvalidFan}
		}
		states = append(states, st)
	}
	return applyFanStates(mgr, states, set)
}
