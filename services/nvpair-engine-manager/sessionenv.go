// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
)

const runtimeDirVariable = "XDG_RUNTIME_DIR"

// adoptUserRuntimeDir gives this process, and so every engine it starts, the
// user's runtime directory when the parent did not pass one. A PAIR started by a
// system service has no login session, so systemd leaves the variable unset, and
// an engine that talks to the user's systemd instance, as Magnitude does, exits
// at startup.
func adoptUserRuntimeDir() {
	if runtime.GOOS != "linux" || os.Getenv(runtimeDirVariable) != "" {
		return
	}
	dir := userRuntimeDir("/run/user", os.Getuid())
	if dir == "" {
		return
	}
	if err := os.Setenv(runtimeDirVariable, dir); err != nil {
		slog.Warn("could not set the user runtime directory", "dir", dir, "err", err)
		return
	}
	slog.Info("using the user runtime directory", "dir", dir)
}

// userRuntimeDir returns the user's directory under root, or "" when there is
// none. Systemd creates it when the user logs in or has lingering enabled.
func userRuntimeDir(root string, uid int) string {
	dir := filepath.Join(root, strconv.Itoa(uid))
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return ""
	}
	return dir
}
