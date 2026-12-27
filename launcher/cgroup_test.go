package main

import "testing"

func TestDetectCPUCores(t *testing.T) {
	if defaultNumCPU() < 1 {
		t.Fatal("defaultNumCPU() returned less than 1")
	}

	tests := []struct {
		files    map[string]string
		name     string
		envCPU   string
		exists   []string
		cpuCount int
		want     int
	}{
		{name: "explicit_env_overrides_cgroup", envCPU: "7", cpuCount: 2, want: 7},
		{name: "cgroup_v2_quota", files: map[string]string{cgroupV2CPUMaxPath: "300000 100000\n"}, exists: []string{cgroupV2ControllersPath}, cpuCount: 16, want: 3},
		{name: "cgroup_v2_sub_one_clamps", files: map[string]string{cgroupV2CPUMaxPath: "50000 100000\n"}, exists: []string{cgroupV2ControllersPath}, cpuCount: 8, want: 1},
		{name: "cgroup_v2_max_fallback", files: map[string]string{cgroupV2CPUMaxPath: "max 100000\n"}, exists: []string{cgroupV2ControllersPath}, cpuCount: 5, want: 5},
		{name: "cgroup_v2_invalid_quota", files: map[string]string{cgroupV2CPUMaxPath: "abc 100000\n"}, exists: []string{cgroupV2ControllersPath}, cpuCount: 9, want: 9},
		{name: "cgroup_v2_zero_period", files: map[string]string{cgroupV2CPUMaxPath: "100000 0\n"}, exists: []string{cgroupV2ControllersPath}, cpuCount: 6, want: 6},
		{name: "cgroup_v2_missing_cpu_max", exists: []string{cgroupV2ControllersPath}, cpuCount: 3, want: 3},
		{name: "cgroup_v1_quota", files: map[string]string{cgroupV1QuotaPath: "250000\n", cgroupV1PeriodPath: "100000\n"}, cpuCount: 8, want: 2},
		{name: "cgroup_v1_unlimited_fallback", files: map[string]string{cgroupV1QuotaPath: "-1\n", cgroupV1PeriodPath: "100000\n"}, cpuCount: 4, want: 4},
		{name: "invalid_env_fallback", envCPU: "invalid", cpuCount: 0, want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupEnvMocks(t, tt.files, tt.exists, tt.cpuCount)
			if got := DetectCPUCores(tt.envCPU); got != tt.want {
				t.Fatalf("DetectCPUCores(%q) = %d, want %d", tt.envCPU, got, tt.want)
			}
		})
	}
}
