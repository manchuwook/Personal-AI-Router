// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"nvpair-shared/schedulerwire"
)

// fakeMagnitude answers only on Magnitude's own paths, as the real one does, so
// a request forwarded on a stock path fails instead of passing by luck.
func fakeMagnitude(t *testing.T, id string, seen *[]string, mu *sync.Mutex) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		*seen = append(*seen, id+" "+r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/inference/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"big","object":"model"}]}`)
		case "/inference/v1/chat/completions", "/inference/v1/responses":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: "+id+"\n\ndata: [DONE]\n\n")
		case "/inference/anthropic/v1/messages":
			_, _ = io.WriteString(w, `{"node":"`+id+`"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func TestMagnitude_ServesStockAPIPathsFromNodeHoldingTheModel(t *testing.T) {
	prof, ok := profileFor("magnitude")
	require.True(t, ok)
	var mu sync.Mutex
	var seen []string
	disc := NewDiscovery()
	for _, id := range []string{"cold", "warm"} {
		n := nodeForModel(t, id, fakeMagnitude(t, id, &seen, &mu).URL, "big")
		if id == "warm" {
			n.Loaded = []string{"big"}
		}
		disc.AddManual(n)
	}
	p := testProxy(prof, disc, 10110)
	// The scheduler prefers the cold node: it is idle and the warm one is not.
	applySnapshot(p, schedulerwire.Priority{Nodes: []string{"cold", "warm"}, Ranks: []schedulerwire.NodeRank{
		{ID: "cold", Rank: 0}, {ID: "warm", Pending: 1, GPUPressure: 1, Rank: 1},
	}})
	front := httptest.NewServer(http.HandlerFunc(p.soleFacade().handleHTTP))
	defer front.Close()

	for path, want := range map[string]string{
		"/v1/chat/completions": "/inference/v1/chat/completions",
		"/v1/responses":        "/inference/v1/responses",
		"/v1/messages":         "/inference/anthropic/v1/messages",
	} {
		seen = nil
		resp, err := http.Post(front.URL+path, "application/json", strings.NewReader(`{"model":"big","stream":true}`))
		require.NoError(t, err)
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode, "%s: %s", path, body)
		require.Contains(t, string(body), "warm")
		require.Equal(t, []string{"warm " + want}, seen)
	}

	resp, err := http.Get(front.URL + "/v1/models")
	require.NoError(t, err)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, 1, strings.Count(string(body), `"big"`), "one merged entry: %s", body)
}
