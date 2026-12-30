// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"sync"
	"time"
)

// grace is how long an engine with this health probe may stop answering before
// that counts against it. Zero, the default, allows none.
func (p *Probe) grace() time.Duration {
	if p == nil {
		return 0
	}
	return time.Duration(p.GraceS) * time.Second
}

// heldModels keeps each engine's last complete model lists, so that an engine
// which restarts itself does not lose its models from every client, and from its
// peers' routing, for the few seconds it is away. A request that reaches it in
// that time fails to connect, and the proxy then tries another node or retries.
type heldModels struct {
	mu      sync.Mutex
	engines map[string]heldAnswer
}

type heldAnswer struct {
	last engineModels
	// missedAt is when the engine first failed to give a complete answer after
	// last. Zero while it answers.
	missedAt time.Time
}

// fill returns r with any list the engine did not answer for taken from its last
// complete answer, until grace has passed since the first miss.
func (h *heldModels) fill(engine string, r engineModels, complete bool, grace time.Duration, now time.Time) engineModels {
	if grace <= 0 {
		return r
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if complete {
		if h.engines == nil {
			h.engines = make(map[string]heldAnswer)
		}
		h.engines[engine] = heldAnswer{last: r}
		return r
	}
	held, ok := h.engines[engine]
	if !ok {
		return r
	}
	if held.missedAt.IsZero() {
		held.missedAt = now
		h.engines[engine] = held
	}
	if now.Sub(held.missedAt) >= grace {
		return r
	}
	if !r.advertisedOK {
		r.advertised, r.advertisedOK = held.last.advertised, held.last.advertisedOK
	}
	if !r.loadedOK {
		r.loaded, r.loadedOK, r.placements = held.last.loaded, held.last.loadedOK, held.last.placements
	}
	return r
}

// forget drops an engine's held lists. A stopped engine has no models to offer.
func (h *heldModels) forget(engine string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.engines, engine)
}
