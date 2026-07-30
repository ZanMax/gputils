//go:build linux

package host

import (
	"os"
	"syscall"
	"time"
)

func readCPUStat() cpuTimes {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return cpuTimes{}
	}
	return parseCPUStat(string(b))
}

func readStaticInfo() Info {
	var info Info
	info.Hostname, _ = os.Hostname()

	if b, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		model, threads, cores := parseCPUInfo(string(b))
		info.CPU.Model = model
		info.CPU.Threads = threads
		info.CPU.Cores = cores
	}
	if b, err := os.ReadFile("/etc/os-release"); err == nil {
		name, ver := parseOSRelease(string(b))
		info.OS.Name = name
		info.OS.Version = ver
	}

	var uts syscall.Utsname
	if err := syscall.Uname(&uts); err == nil {
		info.OS.Kernel = utsString(uts.Release[:])
		info.OS.Arch = utsString(uts.Machine[:])
	}

	return info
}

func readDynamicInfo() dynamicInfo {
	var d dynamicInfo

	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		up := parseUptime(string(b))
		d.uptimeSeconds = int64(up)
		d.bootTime = nowUnix() - d.uptimeSeconds
	}
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		d.loadAvg = parseLoadAvg(string(b))
	}
	if b, err := os.ReadFile("/proc/meminfo"); err == nil {
		total, avail := parseMemInfo(string(b))
		used := uint64(0)
		if total > avail {
			used = total - avail
		}
		d.memory.TotalBytes = total
		d.memory.FreeBytes = avail
		d.memory.UsedBytes = used
		if total > 0 {
			d.memory.UsagePct = round1(float64(used) * 100 / float64(total))
		}
	}

	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err == nil {
		bs := uint64(st.Bsize)
		total := st.Blocks * bs
		free := st.Bavail * bs
		used := uint64(0)
		if total > free {
			used = total - free
		}
		d.disk.Path = "/"
		d.disk.TotalBytes = total
		d.disk.FreeBytes = free
		d.disk.UsedBytes = used
		if total > 0 {
			d.disk.UsagePct = round1(float64(used) * 100 / float64(total))
		}
	}

	return d
}

func utsString(b []int8) string {
	out := make([]byte, 0, len(b))
	for _, c := range b {
		if c == 0 {
			break
		}
		out = append(out, byte(c))
	}
	return string(out)
}

func nowUnix() int64 { return time.Now().Unix() }
