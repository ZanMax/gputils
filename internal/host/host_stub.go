//go:build !linux

package host

func readCPUStat() cpuTimes { return cpuTimes{} }

func readStaticInfo() Info { return Info{} }

func readDynamicInfo() dynamicInfo { return dynamicInfo{} }
