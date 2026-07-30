package host

type Info struct {
	Hostname      string      `json:"hostname"`
	OS            OSInfo      `json:"os"`
	UptimeSeconds int64       `json:"uptime_seconds"`
	BootTime      int64       `json:"boot_time"`
	LoadAvg       LoadAvg     `json:"load_avg"`
	CPU           CPUInfo     `json:"cpu"`
	Memory        MemoryInfo  `json:"memory"`
	Disk          DiskInfo    `json:"disk"`
	Process       ProcessInfo `json:"process"`
}

type OSInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Kernel  string `json:"kernel"`
	Arch    string `json:"arch"`
}

type LoadAvg struct {
	One     float64 `json:"1m"`
	Five    float64 `json:"5m"`
	Fifteen float64 `json:"15m"`
}

type CPUInfo struct {
	Model    string  `json:"model"`
	Cores    int     `json:"cores"`
	Threads  int     `json:"threads"`
	UsagePct float64 `json:"usage_pct"`
}

type MemoryInfo struct {
	TotalBytes uint64  `json:"total_bytes"`
	UsedBytes  uint64  `json:"used_bytes"`
	FreeBytes  uint64  `json:"free_bytes"`
	UsagePct   float64 `json:"usage_pct"`
}

type DiskInfo struct {
	Path       string  `json:"path"`
	TotalBytes uint64  `json:"total_bytes"`
	UsedBytes  uint64  `json:"used_bytes"`
	FreeBytes  uint64  `json:"free_bytes"`
	UsagePct   float64 `json:"usage_pct"`
}

type ProcessInfo struct {
	PID            int    `json:"pid"`
	StartedAt      int64  `json:"started_at"`
	UptimeSeconds  int64  `json:"uptime_seconds"`
	GoVersion      string `json:"go_version"`
	GputilsVersion string `json:"gputils_version"`
}

type cpuTimes struct {
	total uint64
	idle  uint64
}

type dynamicInfo struct {
	uptimeSeconds int64
	bootTime      int64
	loadAvg       LoadAvg
	memory        MemoryInfo
	disk          DiskInfo
}
