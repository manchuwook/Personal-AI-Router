// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"

	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnwrapPullCause_ExtractsUnderlyingDownloadFailure(t *testing.T) {
	test := func(name string, err error, want string) {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, want, unwrapPullCause(err))
		})
	}
	test("command prefix removed", errors.New("action command failed: exit status 1: Error: Download failed: Timed-out. Please try to resume."), "Download failed: Timed-out. Please try to resume.")
	test("engine detail preserved", errors.New(`engine "lmstudio" is not running`), `engine "lmstudio" is not running`)
	test("nil error", nil, "")
}

func TestCommandErrorText_ShowsOnlyTheMessageOfAJSONError(t *testing.T) {
	require.Equal(t, "This repository has no such version.",
		commandErrorText([]byte("{\n  \"error\": {\n    \"message\": \"This repository has no such version.\",\n    \"code\": \"invalid_model_reference\"\n  }\n}\n")))
	require.Equal(t, "Error: plain text", commandErrorText([]byte("Error: plain text\n")))
	require.Equal(t, `{"status":"failed"}`, commandErrorText([]byte(`{"status":"failed"}`)))
}

func TestFormatEnginePullError_ReportsActionableDownloadCause(t *testing.T) {
	err := errors.New("action command failed: exit status 1: Error: Download failed: Timed-out. Please try to resume.")
	got := formatEnginePullError("LM Studio", err)
	want := "LM Studio experienced an error while downloading a model: Download failed: Timed-out. Please try to resume."
	require.Equal(t, want, got)

	got = formatEnginePullError("LM Studio", errors.New(""))
	require.Equal(t, "LM Studio experienced an error while downloading a model.", got, "empty detail:")
}

func TestFormatEnginePullError_IdentifiesStoppedEngine(t *testing.T) {
	err := errors.New(`engine "fake" is not running`)
	got := formatEnginePullError("Fake Engine", err)
	require.Contains(t, got, "Fake Engine experienced an error while downloading a model:", "unexpected prefix")
	require.Contains(t, got, `engine "fake" is not running`, "expected engine detail in")
}
