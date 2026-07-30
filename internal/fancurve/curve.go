package fancurve

type Range struct {
	MinTemp    int `yaml:"min_temp" json:"min_temp"`
	MaxTemp    int `yaml:"max_temp" json:"max_temp"`
	FanSpeed   int `yaml:"fan_speed" json:"fan_speed"`
	Hysteresis int `yaml:"hysteresis" json:"hysteresis"`
}

func SpeedFor(temp, prevSpeed int, ranges []Range) int {
	if len(ranges) == 0 {
		return prevSpeed
	}

	currentRangeIdx := -1
	for i, r := range ranges {
		if prevSpeed == r.FanSpeed {
			if temp > r.MinTemp {
				currentRangeIdx = i
			} else if currentRangeIdx == -1 {
				currentRangeIdx = i
			}
		}
	}

	targetRangeIdx := -1
	for i, r := range ranges {
		if temp > r.MinTemp && temp <= r.MaxTemp {
			targetRangeIdx = i
			break
		}
	}

	if targetRangeIdx == -1 {
		return prevSpeed
	}
	if currentRangeIdx == -1 {
		return ranges[targetRangeIdx].FanSpeed
	}
	if currentRangeIdx == targetRangeIdx {
		return ranges[currentRangeIdx].FanSpeed
	}

	cur := ranges[currentRangeIdx]
	if targetRangeIdx > currentRangeIdx {
		if temp > cur.MaxTemp+cur.Hysteresis {
			return ranges[targetRangeIdx].FanSpeed
		}
	} else {
		if temp <= cur.MinTemp-cur.Hysteresis {
			return ranges[targetRangeIdx].FanSpeed
		}
	}
	return cur.FanSpeed
}

func Validate(ranges []Range) error {
	if len(ranges) == 0 {
		return ErrEmpty
	}
	for i, r := range ranges {
		if r.MinTemp >= r.MaxTemp {
			return &RangeError{Index: i, Msg: "min_temp must be less than max_temp"}
		}
		if r.FanSpeed < 0 || r.FanSpeed > 100 {
			return &RangeError{Index: i, Msg: "fan_speed must be 0..100"}
		}
		if r.Hysteresis < 0 {
			return &RangeError{Index: i, Msg: "hysteresis must be >= 0"}
		}
		if i > 0 && r.MinTemp != ranges[i-1].MaxTemp {
			return &RangeError{Index: i, Msg: "min_temp must equal previous range max_temp (no gaps)"}
		}
	}
	return nil
}

type RangeError struct {
	Index int
	Msg   string
}

func (e *RangeError) Error() string { return "fancurve: range " + itoa(e.Index) + ": " + e.Msg }

var ErrEmpty = &RangeError{Index: -1, Msg: "no ranges"}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var b [20]byte
	pos := len(b)
	for i > 0 {
		pos--
		b[pos] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		pos--
		b[pos] = '-'
	}
	return string(b[pos:])
}
