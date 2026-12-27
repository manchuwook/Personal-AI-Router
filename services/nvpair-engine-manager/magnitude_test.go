// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

// The document follows ModelsListJsonSchema in Magnitude's
// cli/src/commands/models-status-runtime.ts, cut to the fields read here.
func TestMagnitudeLoadedModels_ReadsOnlyTheReadyModel(t *testing.T) {
	m, ok := bundledManifestSet(t)["magnitude"]
	require.True(t, ok)
	doc := json.RawMessage(`{"initializing":false,"models":[
	  {"modelId":"idle","acquisitionState":{"_tag":"Installed","residencyState":{"_tag":"Unloaded"}}},
	  {"modelId":"soon","acquisitionState":{"_tag":"Installed","residencyState":{"_tag":"Loading","fraction":0.4}}},
	  {"modelId":"big","acquisitionState":{"_tag":"Installed","residencyState":{"_tag":"Ready"}}},
	  {"modelId":"absent","acquisitionState":{"_tag":"NotInstalled"}}]}`)
	got, ok := extractStringsResult(doc, m.Actions["loaded_models"].Result)
	require.True(t, ok)
	require.Equal(t, []string{"big"}, got)
}

func TestMagnitudeLoadedModels_RunsTheInstalledCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	bin := filepath.Join(home, ".magnitude", "bin")
	require.NoError(t, os.MkdirAll(bin, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(bin, "magnitude"), []byte(`#!/bin/sh
[ "$*" = "models list --json" ] || exit 2
echo '{"models":[{"modelId":"big","acquisitionState":{"residencyState":{"_tag":"Ready"}}}]}'
`), 0o755))
	m := bundledManifestSet(t)["magnitude"]
	plat := m.Platforms["linux/amd64"]
	act := m.Actions["loaded_models"]
	raw, err := (&Executor{}).runCmdAction(t.Context(), &engineState{plat: &plat}, act, 10100, nil)
	require.NoError(t, err)
	got, ok := extractStringsResult(raw, act.Result)
	require.True(t, ok)
	require.Equal(t, []string{"big"}, got)
}
