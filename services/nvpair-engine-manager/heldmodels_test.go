// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"nvpair-shared/noderec"

	"github.com/stretchr/testify/require"
)

func answeredModels() engineModels {
	return engineModels{
		advertised: []string{"big", "small"}, advertisedOK: true,
		loaded: []string{"big"}, loadedOK: true,
		placements: map[string]noderec.ModelPlacement{"big": {VRAMBytes: 1, RAMBytes: 2}},
	}
}

func TestHeldModels_KeepTheLastListsUntilTheGraceEnds(t *testing.T) {
	const grace = 30 * time.Second
	var h heldModels
	start := time.Now()
	last := answeredModels()
	require.Equal(t, last, h.fill("magnitude", last, true, grace, start))

	// The grace counts from the first miss, not from the last answer.
	missed := start.Add(time.Hour)
	require.Equal(t, last, h.fill("magnitude", engineModels{}, false, grace, missed))
	require.Equal(t, last, h.fill("magnitude", engineModels{}, false, grace, missed.Add(grace-time.Second)))
	require.Equal(t, engineModels{}, h.fill("magnitude", engineModels{}, false, grace, missed.Add(grace)))

	// An answer starts it over.
	h.fill("magnitude", last, true, grace, missed.Add(2*grace))
	require.Equal(t, last, h.fill("magnitude", engineModels{}, false, grace, missed.Add(3*grace)))
}

func TestHeldModels_CompleteAPartialAnswer(t *testing.T) {
	var h heldModels
	h.fill("magnitude", answeredModels(), true, time.Minute, time.Now())

	got := h.fill("magnitude", engineModels{
		advertised: []string{"new", "small"}, advertisedOK: true,
		placements: map[string]noderec.ModelPlacement{"new": {SSDBytes: 9}},
	}, false, time.Minute, time.Now())

	require.Equal(t, []string{"new", "small", "big"}, got.advertised)
	require.Equal(t, []string{"big"}, got.loaded)
	require.Equal(t, map[string]noderec.ModelPlacement{"big": {VRAMBytes: 1, RAMBytes: 2}, "new": {SSDBytes: 9}}, got.placements)
}

// Magnitude answers with an empty list at first after a restart, and says it is
// still reading its models. It gets its own grace for that, however long it was
// away, and is then taken at its word.
func TestHeldModels_KeepModelsWhileARestartedEngineReadsThemAgain(t *testing.T) {
	const grace = 30 * time.Second
	var h heldModels
	last := answeredModels()
	start := time.Now()
	h.fill("magnitude", last, true, grace, start)
	h.fill("magnitude", engineModels{}, false, grace, start)
	reading := engineModels{advertised: []string{}, advertisedOK: true, loaded: []string{}, loadedOK: true, unsettled: true}

	back := start.Add(25 * time.Second)
	for _, after := range []time.Duration{0, grace - time.Second} {
		got := h.fill("magnitude", reading, false, grace, back.Add(after))
		require.Equal(t, last.advertised, got.advertised)
		require.Equal(t, last.placements, got.placements)
		require.Empty(t, got.loaded, "nothing is loaded after a restart, and the engine says so")
		require.True(t, got.loadedOK)
	}
	require.Equal(t, reading, h.fill("magnitude", reading, false, grace, back.Add(grace)))
}

func TestHeldModels_DropWhereAModelWasOnceItIsNoLongerLoaded(t *testing.T) {
	var h heldModels
	last := answeredModels()
	last.placements = map[string]noderec.ModelPlacement{"big": {RAMBytes: 2, Live: true}, "small": {VRAMBytes: 1}}
	h.fill("magnitude", last, true, time.Minute, time.Now())

	away := h.fill("magnitude", engineModels{}, false, time.Minute, time.Now())
	require.Equal(t, last.placements, away.placements)
	back := h.fill("magnitude", engineModels{loadedOK: true, unsettled: true}, false, time.Minute, time.Now())
	require.Equal(t, map[string]noderec.ModelPlacement{"small": {VRAMBytes: 1}}, back.placements)
}

func TestHeldModels_HoldNothingWithoutAGraceOrAfterAStop(t *testing.T) {
	var h heldModels
	h.fill("ollama", answeredModels(), true, 0, time.Now())
	require.Equal(t, engineModels{}, h.fill("ollama", engineModels{}, false, 0, time.Now()))

	h.fill("magnitude", answeredModels(), true, time.Minute, time.Now())
	h.forget("magnitude")
	require.Equal(t, engineModels{}, h.fill("magnitude", engineModels{}, false, time.Minute, time.Now()))
}

// restartingExecutor runs a health loop, probing every second with a two-second
// grace, against a server that up switches on and off.
func restartingExecutor(t *testing.T) (e *Executor, up *atomic.Bool, states func() []bool) {
	t.Helper()
	up = &atomic.Bool{}
	up.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !up.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	require.NoError(t, err)
	port, err := strconv.Atoi(u.Port())
	require.NoError(t, err)

	e = newTestExecutor(t, testEngineManifest("unused"))
	var mu sync.Mutex
	var seen []bool
	e.emit = func(method string, params any) {
		if status, ok := params.(EngineStatus); ok && method == "engine:state-changed" {
			mu.Lock()
			defer mu.Unlock()
			seen = append(seen, status.Healthy)
		}
	}
	st, err := e.state("fake")
	require.NoError(t, err)
	st.plat.Runtime.Health.GraceS = 2
	st.running, st.healthy, st.port = true, true, port
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go e.runHealth(ctx, st, "fake", port, st.gen)
	return e, up, func() []bool {
		mu.Lock()
		defer mu.Unlock()
		return append([]bool(nil), seen...)
	}
}

func TestHealth_IgnoresAnEngineThatIsBackWithinItsGrace(t *testing.T) {
	e, up, states := restartingExecutor(t)
	up.Store(false)
	time.Sleep(1500 * time.Millisecond)
	up.Store(true)
	time.Sleep(3 * time.Second)

	require.Empty(t, states())
	require.Empty(t, e.Errors())
}

func TestHealth_ReportsAnEngineStillAwayAfterItsGrace(t *testing.T) {
	e, up, states := restartingExecutor(t)
	up.Store(false)

	require.Eventually(t, func() bool { return len(states()) == 1 }, 6*time.Second, 20*time.Millisecond)
	require.Equal(t, []bool{false}, states())
	require.Len(t, e.Errors(), 1)

	up.Store(true)
	require.Eventually(t, func() bool { return len(states()) == 2 }, 4*time.Second, 20*time.Millisecond)
	require.Equal(t, []bool{false, true}, states())
}

// The rows follow LocalModelJsonSchema in Magnitude's
// cli/src/commands/json-schemas.ts, cut to the fields read here.
func TestMagnitudePlacement_ReadsEveryModelThatFits(t *testing.T) {
	spec := bundledManifestSet(t)["magnitude"].Actions["loaded_models"].Result
	raw := json.RawMessage(`{"initializing":false,"models":[
	  {"modelId":"huge","servingState":{"_tag":"Assessed","assessment":{"_tag":"Fits","placement":{"deviceBytes":26386354608,"hostBytes":90000000000,"diskBytes":40000000000,"lookupDiskBytes":5}}}},
	  {"modelId":"small","servingState":{"_tag":"Assessed","assessment":{"_tag":"Fits","placement":{"deviceBytes":7139020800,"hostBytes":0,"diskBytes":0,"lookupDiskBytes":0}}}},
	  {"modelId":"new","servingState":{"_tag":"Assessing"}},
	  {"modelId":"nofit","servingState":{"_tag":"Assessed","assessment":{"_tag":"DoesNotFit"}}}]}`)

	require.Equal(t, map[string]noderec.ModelPlacement{
		"huge":  {VRAMBytes: 26386354608, RAMBytes: 90000000000, SSDBytes: 40000000005},
		"small": {VRAMBytes: 7139020800},
	}, extractPlacements(raw, spec))
}

// The amounts are Magnitude 0.3.60's on a 24 GB GPU: a model larger than the
// machine's memory, whose RAM holds far less than planned, and one that fits.
func TestMagnitudePlacement_IsWhereALoadedModelIsNow(t *testing.T) {
	spec := bundledManifestSet(t)["magnitude"].Actions["loaded_models"].Result
	const (
		hugePlan  = `{"deviceBytes":19440999752,"hostBytes":112023060480,"diskBytes":15427584000,"lookupDiskBytes":110784771360}`
		fitsPlan  = `{"deviceBytes":21118938560,"hostBytes":1490362368,"diskBytes":0,"lookupDiskBytes":0}`
		oneGPU    = `[{"backend":"cuda"}]`
		hugeInUse = `[{"modelBytes":21359905792,"contextBytes":308753240},{"modelBytes":35367182336,"contextBytes":0}]`
	)
	hugePlanned := noderec.ModelPlacement{VRAMBytes: 19440999752, RAMBytes: 112023060480, SSDBytes: 126212355360}
	test := func(name, plan, residency string, want noderec.ModelPlacement) {
		t.Run(name, func(t *testing.T) {
			raw := json.RawMessage(`{"models":[{"modelId":"m","acquisitionState":{"residencyState":` + residency +
				`},"servingState":{"assessment":{"placement":` + plan + `}}}]}`)
			require.Equal(t, map[string]noderec.ModelPlacement{"m": want}, extractPlacements(raw, spec))
		})
	}
	ready := func(memory, gpus string) string {
		return `{"_tag":"Ready","allocation":{"memoryDomains":` + memory + `},"devices":` + gpus + `}`
	}
	test("larger than memory", hugePlan, ready(hugeInUse, oneGPU),
		noderec.ModelPlacement{VRAMBytes: 21359905792, RAMBytes: 35367182336, SSDBytes: 200949327464, Live: true})
	test("all in memory", fitsPlan, ready(`[{"modelBytes":21640255240},{"modelBytes":2875932672}]`, oneGPU),
		noderec.ModelPlacement{VRAMBytes: 21640255240, RAMBytes: 2875932672, Live: true})
	// Gemma 4 E4B on Windows, whose tables stay in the file cache.
	test("tables in the file cache", `{"deviceBytes":5520743336,"hostBytes":2807562240,"diskBytes":0,"lookupDiskBytes":0}`,
		ready(`[{"modelBytes":4961093920},{"modelBytes":233963520}]`, oneGPU),
		noderec.ModelPlacement{VRAMBytes: 4961093920, RAMBytes: 3367211656, Live: true})
	test("planned to fit but streaming", `{"deviceBytes":100,"hostBytes":900,"diskBytes":0,"lookupDiskBytes":0}`,
		`{"_tag":"Ready","allocation":{"memoryDomains":[{"modelBytes":100},{"modelBytes":300}],"streaming":{"diskBytes":550}},"devices":`+oneGPU+`}`,
		noderec.ModelPlacement{VRAMBytes: 100, RAMBytes: 300, SSDBytes: 600, Live: true})
	test("unified memory", fitsPlan, ready(`[{"modelBytes":22609300928}]`, oneGPU),
		noderec.ModelPlacement{VRAMBytes: 22609300928, Live: true})
	test("not loaded", hugePlan, `{"_tag":"Unloaded"}`, hugePlanned)
	test("still loading", hugePlan, `{"_tag":"Loading","stage":"compiling"}`, hugePlanned)
	test("two GPUs, which leave RAM out", hugePlan, ready(hugeInUse, `[{"backend":"cuda"},{"backend":"cuda"}]`), hugePlanned)
	test("unreadable amounts", hugePlan, ready(`[{"modelBytes":1},{}]`, oneGPU), hugePlanned)
}

// The replies are Magnitude 0.3.58's just after it starts, and once it is done.
func TestMagnitudeModels_AreSettledOnceItHasAssessedThem(t *testing.T) {
	spec := bundledManifestSet(t)["magnitude"].Actions["loaded_models"].Result
	test := func(name, reply string, want bool) {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, want, resultSettled(json.RawMessage(reply), spec))
		})
	}
	test("initializing", `{"initializing":true,"models":[]}`, false)
	test("assessing", `{"initializing":false,"preparation":{"discovery":{"complete":true},"assessment":{"complete":false}},"models":[]}`, false)
	test("done", `{"initializing":false,"preparation":{"discovery":{"complete":true},"assessment":{"complete":true}},"models":[]}`, true)
}

func TestSweepModels_EmitsWhenAPlacementChanges(t *testing.T) {
	m := loadedActionManifest()
	ex := newTestExecutor(t, m)
	t.Cleanup(func() { _ = ex.Stop("fake") })
	require.NoError(t, ex.Start(t.Context(), "fake"))
	_, prev, _ := ex.sweepModels(t.Context(), modelLists{})
	prev.placement = map[string]map[string]noderec.ModelPlacement{"fake": {"llama3.2:1b": {VRAMBytes: 1}}}

	changed, next, _ := ex.sweepModels(t.Context(), prev)

	// An engine absent from a sweep keeps its last value, as the lists do.
	require.Empty(t, changed)
	require.Equal(t, prev.placement, next.placement)
}

func TestManifest_RejectsMisplacedGraceAndPlacement(t *testing.T) {
	require.Error(t, validateProbe("linux/amd64", "ready", &Probe{HTTP: "http://127.0.0.1/", GraceS: 5}))
	require.Error(t, validateProbe("linux/amd64", "health", &Probe{HTTP: "http://127.0.0.1/", GraceS: -1}))
	require.NoError(t, validateProbe("linux/amd64", "health", &Probe{HTTP: "http://127.0.0.1/", GraceS: 5}))

	action := func(name string, placement *ResultPlacement, settled ...string) error {
		a := Action{HTTP: &ActionHTTP{Method: "GET", Path: "/"},
			Result: &ActionResult{Array: "models", Field: "id", Placement: placement, SettledFields: settled}}
		return a.validate(name)
	}
	whole := &ResultPlacement{VRAM: []string{"a.v"}, RAM: []string{"a.r"}, SSD: []string{"a.s"}}
	require.NoError(t, action("loaded_models", whole, "preparation.done"))
	require.ErrorContains(t, action("list_models", whole), "only valid on loaded_models")
	require.ErrorContains(t, action("list_models", nil, "preparation.done"), "only valid on loaded_models")
	require.ErrorContains(t, action("loaded_models", &ResultPlacement{VRAM: []string{"a.v"}}), "needs vram, ram and ssd")
	require.ErrorContains(t, action("loaded_models", &ResultPlacement{VRAM: []string{"a..v"}, RAM: []string{"r"}, SSD: []string{"s"}}), "not a valid object path")
	require.ErrorContains(t, action("loaded_models", nil, "a..b"), "not a valid object path")

	whole.Loaded = &LoadedPlacement{Memory: "a.memory", Bytes: "bytes", GPUs: "a.gpus", Streamed: "a.disk"}
	require.NoError(t, action("loaded_models", whole))
	whole.Loaded = &LoadedPlacement{Memory: "a.memory", Bytes: "bytes"}
	require.ErrorContains(t, action("loaded_models", whole), "result.placement.loaded path")
}
