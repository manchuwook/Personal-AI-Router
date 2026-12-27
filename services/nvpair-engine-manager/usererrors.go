// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var exitStatusPrefixRe = regexp.MustCompile(`^exit status \d+: `)

// commandErrorText returns what a failed engine command said on stderr. A
// command run with --json may answer {"error":{"message":"..."}}, in which case
// only the message is meant for people.
func commandErrorText(stderr []byte) string {
	text := strings.TrimSpace(string(stderr))
	var reply struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(text), &reply) == nil && reply.Error.Message != "" {
		return reply.Error.Message
	}
	return text
}

// formatEnginePullError renders a user-facing message for a model-pull failure
// attributable to the engine (CLI stderr, engine HTTP response, etc.).
func formatEnginePullError(displayName string, err error) string {
	detail := unwrapPullCause(err)
	if detail == "" {
		return fmt.Sprintf("%s experienced an error while downloading a model.", displayName)
	}
	return fmt.Sprintf("%s experienced an error while downloading a model: %s", displayName, detail)
}

// unwrapPullCause strips internal wrappers so the engine's own diagnostic text
// is shown to the user.
func unwrapPullCause(err error) string {
	if err == nil {
		return ""
	}
	s := strings.TrimSpace(err.Error())
	const actionFailed = "action command failed: "
	if after, ok := strings.CutPrefix(s, actionFailed); ok {
		s = after
	}
	s = exitStatusPrefixRe.ReplaceAllString(s, "")
	s = strings.TrimPrefix(s, "Error: ")
	return strings.TrimSpace(s)
}
