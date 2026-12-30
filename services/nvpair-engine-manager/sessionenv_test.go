// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUserRuntimeDir_ReturnsOnlyAnExistingDirectory(t *testing.T) {
	root := t.TempDir()
	want := filepath.Join(root, "1000")
	require.NoError(t, os.Mkdir(want, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "1001"), nil, 0o600))

	require.Equal(t, want, userRuntimeDir(root, 1000))
	require.Empty(t, userRuntimeDir(root, 1001), "a file is not a runtime directory")
	require.Empty(t, userRuntimeDir(root, 1002))
}

func TestAdoptUserRuntimeDir_KeepsTheInheritedDirectory(t *testing.T) {
	t.Setenv(runtimeDirVariable, "/inherited")

	adoptUserRuntimeDir()

	require.Equal(t, "/inherited", os.Getenv(runtimeDirVariable))
}
