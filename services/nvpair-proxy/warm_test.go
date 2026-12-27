// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"testing"

	"github.com/stretchr/testify/require"

	"nvpair-shared/noderec"
	"nvpair-shared/schedulerwire"
)

// routeWithLoadedNode returns where a request for "big" goes when an idle node
// and a node with the given pending jobs both have the model, and only the
// second one holds it in memory.
func routeWithLoadedNode(t *testing.T, loadedNodePending int) string {
	t.Helper()
	idle, loaded := prNode("idle"), prNode("loaded")
	idle.Models = []string{"big"}
	loaded.Models, loaded.Loaded = []string{"big"}, []string{"big"}
	disc := NewDiscovery()
	disc.AddManual(idle)
	disc.AddManual(loaded)
	p := testProxy(anyProfile(t), disc, 11435)
	applySnapshot(p, schedulerwire.Priority{
		Nodes: []string{"idle", "loaded"},
		Ranks: []schedulerwire.NodeRank{
			{ID: "idle", Rank: 0},
			{ID: "loaded", Pending: loadedNodePending, Rank: 1},
		},
	})

	ordered, _ := p.reserveCandidate(p.soleFacade(), p.soleFacade().resolveCandidates("big"))
	return ordered[0].id
}

func TestReserveCandidate_PrefersBusierNodeHoldingTheModel(t *testing.T) {
	require.Equal(t, "loaded", routeWithLoadedNode(t, 2))
}

func TestReserveCandidate_SpillsToColdNodeWhenLoadedNodeIsOverloaded(t *testing.T) {
	require.Equal(t, "idle", routeWithLoadedNode(t, coldStartPenalty+1))
}

func TestSubscribedToNode_CarriesOnlyThisEnginesLoadedModels(t *testing.T) {
	profile := anyProfile(t)
	other := otherEngine(t, anyCase(t))

	node, accepted := subscribedToNode(profile, noderec.DirectoryNode{
		IdentityVerification: noderec.IdentityLocal,
		HostUUID:             "node-a",
		Name:                 "node-a",
		IP:                   "192.0.2.9",
		Services:             map[noderec.ServiceKey]noderec.ServiceStatus{profile.DiscoveryService: {Port: 11434}},
		LoadedByEngine: map[string][]string{
			profile.Name: {"big"},
			other.Name:   {"small"},
		},
	})

	require.True(t, accepted)
	require.Equal(t, []string{"big"}, node.Loaded)
}

// An engine that loads models on request projects its own local record, which
// replaces the relay's for this machine.
func TestDiscoveryNodes_LocalRecordKeepsLoadedModelsFromRelay(t *testing.T) {
	disc := NewDiscovery()
	disc.SetSubscribed([]Node{{ID: "self", Models: []string{"big"}, Loaded: []string{"big"}}})
	disc.SetLocal(Node{ID: "self", Models: []string{"big", "small"}})

	nodes := disc.Nodes()

	require.Len(t, nodes, 1)
	require.Equal(t, []string{"big", "small"}, nodes[0].Models)
	require.Equal(t, []string{"big"}, nodes[0].Loaded)
}
