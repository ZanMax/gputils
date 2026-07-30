package host

import "testing"

func TestParseMemInfo(t *testing.T) {
	in := "MemTotal:       16384000 kB\nMemFree:         1234000 kB\nMemAvailable:    8192000 kB\n"
	total, avail := parseMemInfo(in)
	if total != 16384000*1024 {
		t.Fatalf("total: %d", total)
	}
	if avail != 8192000*1024 {
		t.Fatalf("avail: %d", avail)
	}
}

func TestParseLoadAvg(t *testing.T) {
	la := parseLoadAvg("0.42 0.51 0.60 1/512 1234\n")
	if la.One != 0.42 || la.Five != 0.51 || la.Fifteen != 0.60 {
		t.Fatalf("loadavg: %+v", la)
	}
}

func TestParseUptime(t *testing.T) {
	if v := parseUptime("12345.67 9876.54\n"); v != 12345.67 {
		t.Fatalf("uptime: %v", v)
	}
}

func TestCPUDelta(t *testing.T) {
	prev := parseCPUStat("cpu  100 0 50 850 0 0 0 0 0 0\n")
	cur := parseCPUStat("cpu  150 0 100 950 0 0 0 0 0 0\n")
	if prev.total != 1000 || prev.idle != 850 {
		t.Fatalf("prev parse: %+v", prev)
	}
	if cur.total != 1200 || cur.idle != 950 {
		t.Fatalf("cur parse: %+v", cur)
	}
	pct := cpuUsageDelta(prev, cur)
	if pct < 49.9 || pct > 50.1 {
		t.Fatalf("expected ~50%%, got %v", pct)
	}
}

func TestParseCPUInfo(t *testing.T) {
	in := `processor	: 0
model name	: Test CPU
physical id	: 0
core id		: 0

processor	: 1
model name	: Test CPU
physical id	: 0
core id		: 1

processor	: 2
model name	: Test CPU
physical id	: 0
core id		: 0

processor	: 3
model name	: Test CPU
physical id	: 0
core id		: 1
`
	model, threads, cores := parseCPUInfo(in)
	if model != "Test CPU" {
		t.Fatalf("model: %q", model)
	}
	if threads != 4 {
		t.Fatalf("threads: %d", threads)
	}
	if cores != 2 {
		t.Fatalf("cores: %d", cores)
	}
}

func TestParseOSRelease(t *testing.T) {
	in := "NAME=\"Ubuntu\"\nVERSION_ID=\"22.04\"\nPRETTY_NAME=\"Ubuntu 22.04\"\n"
	name, ver := parseOSRelease(in)
	if name != "Ubuntu" || ver != "22.04" {
		t.Fatalf("os: %q %q", name, ver)
	}
}
