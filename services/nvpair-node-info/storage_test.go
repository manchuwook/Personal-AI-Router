// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/stretchr/testify/require"
)

func testSampler(readBytes *uint64) *storageSampler {
	return &storageSampler{
		path:   "/home/user",
		device: "sda1",
		usage: func(string) (*disk.UsageStat, error) {
			return &disk.UsageStat{Total: 1000, Free: 400}, nil
		},
		counters: func(...string) (map[string]disk.IOCountersStat, error) {
			if readBytes == nil {
				return nil, errors.New("unavailable")
			}
			return map[string]disk.IOCountersStat{"sda1": {ReadBytes: *readBytes}}, nil
		},
	}
}

func TestStorageSampler_ReportsTheReadRateFromTheSecondSample(t *testing.T) {
	read := uint64(5000)
	s := testSampler(&read)
	start := time.Now()

	first := s.sample(start)
	require.Equal(t, &StorageInfo{TotalBytes: 1000, FreeBytes: 400}, first)

	read += 6000
	second := s.sample(start.Add(2 * time.Second))
	require.NotNil(t, second.ReadBytesPerSecond)
	require.EqualValues(t, 3000, *second.ReadBytesPerSecond)

	idle := s.sample(start.Add(4 * time.Second))
	require.NotNil(t, idle.ReadBytesPerSecond, "an idle drive is zero, not unknown")
	require.Zero(t, *idle.ReadBytesPerSecond)
}

func TestStorageSampler_OmitsTheRateAfterACounterReset(t *testing.T) {
	read := uint64(5000)
	s := testSampler(&read)
	start := time.Now()
	s.sample(start)

	read = 10
	require.Nil(t, s.sample(start.Add(time.Second)).ReadBytesPerSecond)
}

func TestStorageSampler_KeepsTheSpaceWhenCountersAreUnavailable(t *testing.T) {
	require.Equal(t, &StorageInfo{TotalBytes: 1000, FreeBytes: 400}, testSampler(nil).sample(time.Now()))
}

func TestStorageSampler_ReportsNothingWhenTheDriveCannotBeRead(t *testing.T) {
	s := testSampler(nil)
	s.usage = func(string) (*disk.UsageStat, error) { return nil, errors.New("gone") }
	require.Nil(t, s.sample(time.Now()))
}

func TestDeviceHolding_PicksTheInnermostMount(t *testing.T) {
	partitions := []disk.PartitionStat{
		{Device: "/dev/sda2", Mountpoint: "/"},
		{Device: "/dev/sdb1", Mountpoint: "/home"},
		{Device: "/dev/sdc1", Mountpoint: "/home/user2"},
	}
	require.Equal(t, "/dev/sdb1", deviceHolding("/home/user", partitions))
	require.Equal(t, "/dev/sdc1", deviceHolding("/home/user2", partitions))
	require.Equal(t, "/dev/sda2", deviceHolding("/root", partitions))
	require.Empty(t, deviceHolding("/root", nil))
}
