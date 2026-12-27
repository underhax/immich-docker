package main

import (
	"runtime"
	"strconv"
	"strings"
)

const (
	cgroupV2ControllersPath = "/sys/fs/cgroup/cgroup.controllers"
	cgroupV2CPUMaxPath      = "/sys/fs/cgroup/cpu.max"
	cgroupV1QuotaPath       = "/sys/fs/cgroup/cpu/cpu.cfs_quota_us"
	cgroupV1PeriodPath      = "/sys/fs/cgroup/cpu/cpu.cfs_period_us"
)

func defaultNumCPU() int {
	return runtime.NumCPU()
}

var numCPU = defaultNumCPU

func parsePositiveInt(raw string) (int, bool) {
	val, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || val <= 0 {
		return 0, false
	}
	return val, true
}

func parseCPUQuota(quotaRaw, periodRaw string) (int, bool) {
	quota, errQuota := strconv.ParseInt(strings.TrimSpace(quotaRaw), 10, 64)
	period, errPeriod := strconv.ParseInt(strings.TrimSpace(periodRaw), 10, 64)
	if errQuota != nil || errPeriod != nil || quota <= 0 || period <= 0 {
		return 0, false
	}
	return max(1, int(quota/period)), true
}

func readCgroupV2Cores() (int, bool) {
	data, err := readFile(cgroupV2CPUMaxPath)
	if err != nil {
		return 0, false
	}
	fields := strings.Fields(string(data))
	if len(fields) < 2 || fields[0] == "max" {
		return 0, false
	}
	return parseCPUQuota(fields[0], fields[1])
}

func readCgroupV1Cores() (int, bool) {
	quotaBytes, errQuota := readFile(cgroupV1QuotaPath)
	periodBytes, errPeriod := readFile(cgroupV1PeriodPath)
	if errQuota != nil || errPeriod != nil {
		return 0, false
	}
	return parseCPUQuota(string(quotaBytes), string(periodBytes))
}

// DetectCPUCores resolves the effective CPU quota so UV_THREADPOOL_SIZE matches
// container cgroup limits instead of over-allocating threads on multi-core hosts.
func DetectCPUCores(envCPU string) int {
	if cores, ok := parsePositiveInt(envCPU); ok {
		return cores
	}

	if _, err := statFile(cgroupV2ControllersPath); err == nil {
		if cores, ok := readCgroupV2Cores(); ok {
			return cores
		}
	} else if cores, ok := readCgroupV1Cores(); ok {
		return cores
	}

	return max(1, numCPU())
}
