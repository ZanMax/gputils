package fancurve

import "testing"

func ranges() []Range {
	return []Range{
		{MinTemp: 0, MaxTemp: 40, FanSpeed: 30, Hysteresis: 3},
		{MinTemp: 40, MaxTemp: 60, FanSpeed: 50, Hysteresis: 3},
		{MinTemp: 60, MaxTemp: 80, FanSpeed: 75, Hysteresis: 3},
		{MinTemp: 80, MaxTemp: 100, FanSpeed: 100, Hysteresis: 0},
	}
}

func TestSpeedForBasic(t *testing.T) {
	r := ranges()
	cases := []struct {
		temp, prev, want int
	}{
		{20, 0, 30},
		{50, 0, 50},
		{70, 0, 75},
		{90, 0, 100},
	}
	for _, c := range cases {
		if got := SpeedFor(c.temp, c.prev, r); got != c.want {
			t.Errorf("temp=%d prev=%d: got %d want %d", c.temp, c.prev, got, c.want)
		}
	}
}

func TestSpeedForHysteresisHeating(t *testing.T) {
	r := ranges()
	if got := SpeedFor(41, 30, r); got != 30 {
		t.Errorf("hysteresis heating: got %d want 30 (within hysteresis)", got)
	}
	if got := SpeedFor(44, 30, r); got != 50 {
		t.Errorf("hysteresis heating exceed: got %d want 50", got)
	}
}

func TestSpeedForHysteresisCooling(t *testing.T) {
	r := ranges()
	if got := SpeedFor(39, 50, r); got != 50 {
		t.Errorf("hysteresis cooling: got %d want 50", got)
	}
	if got := SpeedFor(37, 50, r); got != 30 {
		t.Errorf("hysteresis cooling exceed: got %d want 30", got)
	}
}

func TestSpeedForOutOfBounds(t *testing.T) {
	r := ranges()
	if got := SpeedFor(200, 50, r); got != 50 {
		t.Errorf("out of bounds: got %d want prev", got)
	}
}

func TestSpeedForEmpty(t *testing.T) {
	if got := SpeedFor(50, 42, nil); got != 42 {
		t.Errorf("empty: got %d want 42", got)
	}
}

func TestValidateOK(t *testing.T) {
	if err := Validate(ranges()); err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
}

func TestValidateGap(t *testing.T) {
	bad := []Range{
		{MinTemp: 0, MaxTemp: 40, FanSpeed: 30},
		{MinTemp: 50, MaxTemp: 60, FanSpeed: 50},
	}
	if err := Validate(bad); err == nil {
		t.Fatal("expected gap error")
	}
}

func TestValidateInvalidSpeed(t *testing.T) {
	bad := []Range{{MinTemp: 0, MaxTemp: 10, FanSpeed: 200}}
	if err := Validate(bad); err == nil {
		t.Fatal("expected speed error")
	}
}

func TestValidateInvalidRange(t *testing.T) {
	bad := []Range{{MinTemp: 50, MaxTemp: 40, FanSpeed: 50}}
	if err := Validate(bad); err == nil {
		t.Fatal("expected range error")
	}
}

func TestValidateNegativeHysteresis(t *testing.T) {
	bad := []Range{{MinTemp: 0, MaxTemp: 10, FanSpeed: 30, Hysteresis: -1}}
	if err := Validate(bad); err == nil {
		t.Fatal("expected hysteresis error")
	}
}

func TestValidateEmpty(t *testing.T) {
	if err := Validate(nil); err == nil {
		t.Fatal("expected empty error")
	}
}
