// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Magnitude downloads in its service: `magnitude models pull` returns once the
// service has accepted the request. The model's state then moves through
// `magnitude models list`, which is what this follows.

// magnitudePollInterval spaces the reads of the model list during a download.
// Tests shorten it.
var magnitudePollInterval = 2 * time.Second

// magnitudeMissingPolls is how many reads in a row may lack an accepted
// download before it counts as gone, since the list can trail the request.
const magnitudeMissingPolls = 5

// magnitudePullReply is what `magnitude models pull --json` prints. A model
// named by its ID is answered directly; one added from Hugging Face is answered
// under Added, because Magnitude chooses the ID.
type magnitudePullReply struct {
	ModelID string `json:"modelId"`
	Outcome string `json:"outcome"`
	Added   *struct {
		ModelID string `json:"modelId"`
		Outcome string `json:"outcome"`
	} `json:"added"`
}

// target returns the model's ID and whether a download was started for it.
func (r magnitudePullReply) target() (id string, downloading bool) {
	if r.Added != nil {
		return r.Added.ModelID, r.Added.Outcome == "Started"
	}
	return r.ModelID, r.Outcome == "Installing" || r.Outcome == "Updating"
}

type magnitudeModelState struct {
	Tag      string `json:"_tag"`
	Progress struct {
		CompletedBytes int64 `json:"completedBytes"`
		TotalBytes     int64 `json:"totalBytes"`
	} `json:"progress"`
	Failure struct {
		Tag     string `json:"_tag"`
		Message string `json:"message"`
	} `json:"failure"`
}

func (s magnitudeModelState) failure() string {
	if s.Failure.Message != "" {
		return s.Failure.Message
	}
	switch s.Failure.Tag {
	case "InsufficientDiskSpace":
		return "there is not enough free disk space"
	case "HuggingFaceAccessRequired":
		return "Hugging Face requires access to this model; sign in with `magnitude hf login` on that device"
	case "NetworkUnavailable", "SourceUnavailable":
		return "the model source could not be reached"
	case "CorruptDownload":
		return "the downloaded files were corrupt"
	case "Interrupted":
		return "the download was interrupted"
	case "":
		return "Magnitude reported a failed download"
	default:
		return "Magnitude reported " + s.Failure.Tag
	}
}

func (e *Executor) pullMagnitudeModel(ctx context.Context, st *engineState, engine, model string, act Action, params json.RawMessage, watchdog *pullProgressWatchdog) (result json.RawMessage, pullErr error) {
	// Stopping the command does not stop a download the service has accepted,
	// so the request is always seen through to its answer.
	startCtx, cancelStart := context.WithTimeout(context.WithoutCancel(ctx), e.pullStartTimeout)
	defer cancelStart()
	raw, err := e.runCmdAction(startCtx, st, act, 0, params)
	if err != nil {
		return nil, fmt.Errorf("pull %q: %w", model, err)
	}
	var reply magnitudePullReply
	if err := json.Unmarshal(raw, &reply); err != nil {
		return nil, stopUnconfirmed(fmt.Errorf("pull %q: unexpected answer from Magnitude: %w", model, err))
	}
	id, downloading := reply.target()
	if id == "" {
		return nil, stopUnconfirmed(fmt.Errorf("pull %q: Magnitude did not say which model it is downloading", model))
	}
	if !downloading {
		return raw, nil
	}

	settled := false
	defer func() {
		if settled {
			return
		}
		if ctx.Err() != nil {
			pullErr = pullStopped(ctx, model)
		}
		cleanupCtx, cancelCleanup := context.WithTimeout(context.WithoutCancel(ctx), e.pullCleanupTimeout)
		defer cancelCleanup()
		if _, err := e.runMagnitudeCLI(cleanupCtx, st, "models", "cancel", id, "--json"); err != nil {
			pullErr = errors.Join(pullErr, stopUnconfirmed(fmt.Errorf("pull %q: could not confirm download stopped: %w", model, err)))
		}
	}()

	poll := time.NewTicker(magnitudePollInterval)
	defer poll.Stop()
	lastPercent, missing := -1, 0
	for {
		state, found, err := e.magnitudeModelState(ctx, st, id)
		switch {
		case ctx.Err() != nil:
			return nil, watchdog.resolveError(ctx, ctx.Err())
		case err != nil || !found || state.Tag == "NotInstalled":
			// One unreadable or not yet updated list says nothing about the
			// download. A run of them does.
			missing++
			if missing < magnitudeMissingPolls {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("pull %q: read download progress: %w", model, err)
			}
			settled = true
			return nil, fmt.Errorf("pull %q: the download was stopped in Magnitude", model)
		case state.Tag == "Installing" || state.Tag == "Updating":
			missing = 0
			watchdog.recordProgress(id, state.Progress.CompletedBytes)
			percent := 0
			if state.Progress.TotalBytes > 0 {
				percent = int(state.Progress.CompletedBytes * 100 / state.Progress.TotalBytes)
			}
			if percent != lastPercent {
				lastPercent = percent
				e.emitPullProgress(ProgressEvent{Engine: engine, Model: model, Op: "pull", Stage: "downloading", Percent: percent, Message: model})
			}
		case state.Tag == "InstallFailed" || state.Tag == "UpdateFailed":
			settled = true
			return nil, fmt.Errorf("pull %q: %s", model, state.failure())
		default:
			// Every other state is of a model whose files are on this device,
			// including one Magnitude is still tuning for the GPU.
			settled = true
			return raw, nil
		}
		select {
		case <-ctx.Done():
			return nil, watchdog.resolveError(ctx, ctx.Err())
		case <-poll.C:
		}
	}
}

// magnitudeModelState reads one model's state from Magnitude's model list.
func (e *Executor) magnitudeModelState(ctx context.Context, st *engineState, id string) (state magnitudeModelState, found bool, err error) {
	out, err := e.runMagnitudeCLI(ctx, st, "models", "list", "--json")
	if err != nil {
		return state, false, err
	}
	var list struct {
		Models []struct {
			ModelID string              `json:"modelId"`
			State   magnitudeModelState `json:"acquisitionState"`
		} `json:"models"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return state, false, fmt.Errorf("decode Magnitude's model list: %w", err)
	}
	for _, m := range list.Models {
		if m.ModelID == id {
			return m.State, true, nil
		}
	}
	return state, false, nil
}

func (e *Executor) runMagnitudeCLI(ctx context.Context, st *engineState, args ...string) (string, error) {
	cli := strings.TrimSpace(st.plat.Runtime.CLI)
	if cli == "" {
		return "", errors.New("the manifest does not name Magnitude's command")
	}
	return e.runCommandOutput(ctx, append([]string{expandPath(cli)}, args...))
}
