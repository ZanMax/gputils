package gpu

type PowerInfo struct {
	Supported bool   `json:"supported"`
	LimitW    uint32 `json:"limit_w"`
	MinLimitW uint32 `json:"min_limit_w"`
	MaxLimitW uint32 `json:"max_limit_w"`
	UsageW    uint32 `json:"usage_w"`
}

type FanInfo struct {
	Index    int  `json:"index"`
	SpeedPct int  `json:"speed_pct"`
	Auto     bool `json:"auto"`
}

type Stats struct {
	UtilGPUPct int    `json:"util_gpu_pct"`
	UtilMemPct int    `json:"util_mem_pct"`
	MemUsedMB  uint64 `json:"mem_used_mb"`
	MemTotalMB uint64 `json:"mem_total_mb"`
	TempC      int    `json:"temp_c"`
}

type PCIInfo struct {
	Gen      int `json:"gen"`
	Width    int `json:"width"`
	MaxGen   int `json:"max_gen"`
	MaxWidth int `json:"max_width"`
}

type Snapshot struct {
	Index int       `json:"index"`
	Name  string    `json:"name"`
	UUID  string    `json:"uuid"`
	Stats Stats     `json:"stats"`
	Power PowerInfo `json:"power"`
	Fans  []FanInfo `json:"fans"`
	PCI   PCIInfo   `json:"pci"`
}
