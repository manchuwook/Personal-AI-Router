// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"maps"
	"slices"
	"sync"
	"time"

	"nvpair-shared/noderec"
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
	// missedAt is when the engine first gave less than a complete answer after
	// last, and answeredAt when it first answered again without having read all
	// its models. Both are zero while its answers are complete.
	missedAt, answeredAt time.Time
}

// fill returns r completed from the engine's last complete answer: a list it did
// not give is the last one, and models it has not listed again yet stay listed.
// It does so until grace has passed since the engine went away, and for another
// grace after it is back, in which it reads its models again. After that r stands
// as it is, so a model that is really gone does not stay.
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
	}
	if r.unsettled && held.answeredAt.IsZero() {
		held.answeredAt = now
	}
	h.engines[engine] = held
	since := held.missedAt
	if !held.answeredAt.IsZero() {
		since = held.answeredAt
	}
	if now.Sub(since) >= grace {
		return r
	}

	last := held.last
	advertised := slices.Clone(r.advertised)
	for _, model := range last.advertised {
		if !slices.Contains(advertised, model) {
			advertised = append(advertised, model)
		}
	}
	r.advertised, r.advertisedOK = advertised, r.advertisedOK || last.advertisedOK
	if !r.loadedOK {
		r.loaded, r.loadedOK = last.loaded, last.loadedOK
	}
	placements := maps.Clone(last.placements)
	if placements == nil {
		placements = make(map[string]noderec.ModelPlacement)
	}
	maps.Copy(placements, r.placements)
	// Where a model's weights were says nothing once it is no longer loaded.
	maps.DeleteFunc(placements, func(model string, p noderec.ModelPlacement) bool {
		return p.Live && !slices.Contains(r.loaded, model)
	})
	r.placements = placements
	return r
}

// forget drops an engine's held lists. A stopped engine has no models to offer.
func (h *heldModels) forget(engine string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.engines, engine)
}
