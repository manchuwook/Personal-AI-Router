// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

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

// magnitudeExecutor runs the bundled manifest against a stand-in command that
// records its arguments and answers `models list` with one state per call, the
// last one repeating.
func magnitudeExecutor(t *testing.T, pullReply string, states ...string) (e *Executor, calls func() []string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in command is a shell script")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	bin := filepath.Join(home, ".magnitude", "bin")
	require.NoError(t, os.MkdirAll(bin, 0o755))
	for i, state := range states {
		list := `{"models":[{"modelId":"owner/big","acquisitionState":` + state + `}]}`
		require.NoError(t, os.WriteFile(filepath.Join(home, "list"+strconv.Itoa(i+1)), []byte(list), 0o600))
	}
	require.NoError(t, os.WriteFile(filepath.Join(home, "pull"), []byte(pullReply), 0o600))
	script := `#!/bin/sh
echo "$*" >> "$HOME/calls"
case "$1 $2" in
"models list")
	n=$(grep -c "^models list" "$HOME/calls")
	[ -f "$HOME/list$n" ] || n=` + strconv.Itoa(len(states)) + `
	cat "$HOME/list$n" ;;
"models pull") cat "$HOME/pull" ;;
*) echo '{}' ;;
esac
`
	require.NoError(t, os.WriteFile(filepath.Join(bin, "magnitude"), []byte(script), 0o755))

	interval := magnitudePollInterval
	magnitudePollInterval = 5 * time.Millisecond
	t.Cleanup(func() { magnitudePollInterval = interval })
	return newTestExecutor(t, bundledManifestSet(t)["magnitude"]), func() []string {
		data, err := os.ReadFile(filepath.Join(home, "calls"))
		require.NoError(t, err)
		return strings.Split(strings.TrimSpace(string(data)), "\n")
	}
}

const (
	magnitudeStarted    = `{"_tag":"HuggingFace","repository":"owner/repo","versionRequested":true,"added":{"modelId":"owner/big","outcome":"Started"}}`
	magnitudeInstalling = `{"_tag":"Installing","progress":{"stage":"downloading","completedBytes":25,"totalBytes":100}}`
)

func TestMagnitudeLoadedModels_RunsTheInstalledCLI(t *testing.T) {
	e, _ := magnitudeExecutor(t, "", `{"_tag":"Installed","residencyState":{"_tag":"Ready"}}`)
	act := e.reg.engines["magnitude"].Actions["loaded_models"]

	raw, err := e.Action(t.Context(), "magnitude", "loaded_models", nil)

	require.NoError(t, err)
	got, ok := extractStringsResult(raw, act.Result)
	require.True(t, ok)
	require.Equal(t, []string{"owner/big"}, got)
}

func TestMagnitudePull_FollowsTheDownloadUntilTheModelIsInstalled(t *testing.T) {
	e, calls := magnitudeExecutor(t, magnitudeStarted, magnitudeInstalling, `{"_tag":"Optimizing","progress":{"stage":"tuning"}}`)
	progress, unsubscribe := e.progress.subscribe("magnitude")
	defer unsubscribe()

	_, err := e.PullModelStream(t.Context(), "magnitude", "owner/repo:Q4_K_M", nil)

	require.NoError(t, err)
	require.Equal(t, 25, (<-progress).Percent)
	require.Equal(t, []string{"models pull owner/repo:Q4_K_M --json", "models list --json", "models list --json"}, calls())
}

func TestMagnitudePull_ReturnsAtOnceForAModelAlreadyOnTheDevice(t *testing.T) {
	e, calls := magnitudeExecutor(t, `{"_tag":"Model","modelId":"owner/big","outcome":"AlreadyCurrent"}`)

	_, err := e.PullModelStream(t.Context(), "magnitude", "owner/big", nil)

	require.NoError(t, err)
	require.Equal(t, []string{"models pull owner/big --json"}, calls())
}

func TestMagnitudePull_ReportsWhyADownloadFailed(t *testing.T) {
	e, _ := magnitudeExecutor(t, magnitudeStarted, magnitudeInstalling, `{"_tag":"InstallFailed","failure":{"_tag":"InsufficientDiskSpace","requiredBytes":2,"availableBytes":1}}`)

	_, err := e.PullModelStream(t.Context(), "magnitude", "owner/repo:Q4_K_M", nil)

	require.ErrorContains(t, err, "not enough free disk space")
}

func TestMagnitudePull_FailsWhenTheDownloadIsStoppedInMagnitude(t *testing.T) {
	e, _ := magnitudeExecutor(t, magnitudeStarted, magnitudeInstalling, `{"_tag":"NotInstalled"}`)

	_, err := e.PullModelStream(t.Context(), "magnitude", "owner/repo:Q4_K_M", nil)

	require.ErrorContains(t, err, "stopped in Magnitude")
}

// Ending the command would leave Magnitude's service downloading.
func TestMagnitudePull_CancelStopsTheDownloadInMagnitude(t *testing.T) {
	e, calls := magnitudeExecutor(t, magnitudeStarted, magnitudeInstalling)
	progress, unsubscribe := e.progress.subscribe("magnitude")
	defer unsubscribe()
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		<-progress
		cancel()
	}()

	_, err := e.PullModelStream(ctx, "magnitude", "owner/repo:Q4_K_M", nil)

	require.ErrorIs(t, err, context.Canceled)
	require.Contains(t, calls(), "models cancel owner/big --json")
}
