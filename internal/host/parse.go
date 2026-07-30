package host

import (
	"strconv"
	"strings"
)

func parseMemInfo(s string) (total, available uint64) {
	for _, line := range strings.Split(s, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		key := strings.TrimSuffix(fields[0], ":")
		val, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		val *= 1024
		switch key {
		case "MemTotal":
			total = val
		case "MemAvailable":
			available = val
		}
	}
	return
}

func parseLoadAvg(s string) LoadAvg {
	fields := strings.Fields(s)
	var la LoadAvg
	if len(fields) >= 3 {
		la.One, _ = strconv.ParseFloat(fields[0], 64)
		la.Five, _ = strconv.ParseFloat(fields[1], 64)
		la.Fifteen, _ = strconv.ParseFloat(fields[2], 64)
	}
	return la
}

func parseUptime(s string) float64 {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(fields[0], 64)
	return v
}

func parseCPUStat(s string) cpuTimes {
	for _, line := range strings.Split(s, "\n") {
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		var ct cpuTimes
		for i := 1; i < len(fields); i++ {
			v, err := strconv.ParseUint(fields[i], 10, 64)
			if err != nil {
				continue
			}
			ct.total += v
			if i == 4 {
				ct.idle = v
			}
		}
		return ct
	}
	return cpuTimes{}
}

func cpuUsageDelta(prev, cur cpuTimes) float64 {
	dt := int64(cur.total) - int64(prev.total)
	di := int64(cur.idle) - int64(prev.idle)
	if dt <= 0 {
		return 0
	}
	usage := float64(dt-di) * 100 / float64(dt)
	if usage < 0 {
		usage = 0
	}
	if usage > 100 {
		usage = 100
	}
	return usage
}

func parseCPUInfo(s string) (model string, threads, cores int) {
	type key struct{ phys, core string }
	pairs := map[key]struct{}{}
	var curPhys, curCore string
	flush := func() {
		if curPhys != "" || curCore != "" {
			pairs[key{curPhys, curCore}] = struct{}{}
		}
		curPhys, curCore = "", ""
	}
	for _, line := range strings.Split(s, "\n") {
		if line == "" {
			flush()
			continue
		}
		idx := strings.Index(line, ":")
		if idx < 0 {
			continue
		}
		k := strings.TrimSpace(line[:idx])
		v := strings.TrimSpace(line[idx+1:])
		switch k {
		case "processor":
			threads++
		case "model name":
			if model == "" {
				model = v
			}
		case "physical id":
			curPhys = v
		case "core id":
			curCore = v
		}
	}
	flush()
	cores = len(pairs)
	if cores == 0 {
		cores = threads
	}
	return
}

func parseOSRelease(s string) (name, version string) {
	for _, line := range strings.Split(s, "\n") {
		idx := strings.Index(line, "=")
		if idx < 0 {
			continue
		}
		k := line[:idx]
		v := strings.Trim(line[idx+1:], `"`)
		switch k {
		case "NAME":
			name = v
		case "VERSION_ID":
			version = v
		}
	}
	return
}
