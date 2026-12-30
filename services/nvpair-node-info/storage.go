// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"nvpair-shared/noderec"
)

// StorageInfo is the space and read rate of the drive that holds the user's home
// directory, where every bundled engine keeps its models by default. Models kept
// on another drive are not covered.
type StorageInfo = noderec.StorageInfo

const storageInterval = 2 * time.Second

// storageMonitor samples the drive on its own goroutine, apart from the stats
// collectors, because a home directory on a network share can block a read for
// as long as its server is away.
type storageMonitor struct {
	latest atomic.Pointer[StorageInfo]
	stop   chan struct{}
}

func startStorageMonitor() *storageMonitor {
	m := &storageMonitor{stop: make(chan struct{})}
	home, err := os.UserHomeDir()
	if err != nil {
		slog.Warn("no home directory; storage will not be reported", "err", err)
		return m
	}
	if resolved, err := filepath.EvalSymlinks(home); err == nil {
		home = resolved
	}
	go func() {
		s := storageSampler{path: home, device: storageDevice(home), usage: disk.Usage, counters: disk.IOCounters}
		ticker := time.NewTicker(storageInterval)
		defer ticker.Stop()
		for {
			m.latest.Store(s.sample(time.Now()))
			select {
			case <-m.stop:
				return
			case <-ticker.C:
			}
		}
	}()
	return m
}

// Stop ends sampling. It does not wait, since a read may be blocked.
func (m *storageMonitor) Stop() { close(m.stop) }

// Snapshot returns the latest sample, or nil when there is none.
func (m *storageMonitor) Snapshot() *StorageInfo { return m.latest.Load() }

// storageSampler turns the drive's cumulative read counter into a rate.
type storageSampler struct {
	path string
	// device names the drive in counters. Empty when the platform has no counter
	// for it, which leaves the read rate out.
	device   string
	usage    func(path string) (*disk.UsageStat, error)
	counters func(names ...string) (map[string]disk.IOCountersStat, error)

	prevBytes uint64
	prevAt    time.Time
}

func (s *storageSampler) sample(now time.Time) *StorageInfo {
	usage, err := s.usage(s.path)
	if err != nil || usage.Total == 0 {
		slog.Debug("read storage usage failed", "path", s.path, "err", err)
		return nil
	}
	info := &StorageInfo{TotalBytes: usage.Total, FreeBytes: usage.Free}
	if s.device == "" {
		return info
	}
	// The error can be about another drive, so the map decides.
	counters, err := s.counters(s.device)
	counter, ok := counters[s.device]
	if !ok {
		slog.Debug("read storage counters failed", "device", s.device, "err", err)
		s.prevAt = time.Time{}
		return info
	}
	if elapsed := now.Sub(s.prevAt); !s.prevAt.IsZero() && elapsed > 0 && counter.ReadBytes >= s.prevBytes {
		rate := uint64(float64(counter.ReadBytes-s.prevBytes) / elapsed.Seconds())
		info.ReadBytesPerSecond = &rate
	}
	s.prevBytes, s.prevAt = counter.ReadBytes, now
	return info
}

// storageDevice returns the name gopsutil's I/O counters use for the drive that
// holds path, or "" where it has none. macOS counts whole physical disks, which
// an APFS volume cannot be matched to.
func storageDevice(path string) string {
	switch runtime.GOOS {
	case "windows":
		return strings.ToUpper(filepath.VolumeName(path))
	case "linux":
		partitions, err := disk.Partitions(false)
		if err != nil {
			slog.Debug("list partitions failed", "err", err)
			return ""
		}
		device := deviceHolding(path, partitions)
		if !strings.HasPrefix(device, "/dev/") {
			return ""
		}
		// An LVM or encrypted volume is a link to the dm-N the counters name.
		if resolved, err := filepath.EvalSymlinks(device); err == nil {
			device = resolved
		}
		return filepath.Base(device)
	default:
		return ""
	}
}

// deviceHolding returns the device of the innermost mount that contains path.
func deviceHolding(path string, partitions []disk.PartitionStat) string {
	device, longest := "", -1
	for _, p := range partitions {
		mount := strings.TrimSuffix(p.Mountpoint, "/")
		if (path == mount || strings.HasPrefix(path, mount+"/")) && len(mount) > longest {
			device, longest = p.Device, len(mount)
		}
	}
	return device
}
