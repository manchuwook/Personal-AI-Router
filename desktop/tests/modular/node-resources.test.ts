// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from 'vitest'

vi.mock('electron', () => ({ BrowserWindow: { getAllWindows: () => [] } }))
vi.mock('@/electron/window', () => ({ createOverviewWindow: vi.fn() }))
vi.mock('@/electron/service-bridge/broadcaster', () => ({
    emitBridgePush: vi.fn<typeof emitBridgePush>()
}))

import { emitBridgePush } from '@/electron/service-bridge/broadcaster'
import { getModularBridgeState } from '@/electron/service-bridge/modular-state'
import type { JsonValue } from '@/electron/service-bridge/json-rpc-subprocess'
import { CHART_COLORS } from '@/ui/constants/colors'
import { buildRadialChartMetrics } from '@/ui/utils/build-radial-chart-metrics'
import { formatStorage } from '@/ui/utils/formatters'
import { placementSegments, placementStatus } from '@/ui/utils/model-placement'

const GiB = 1024 ** 3
const placement = { vramBytes: 24 * GiB, ramBytes: 90 * GiB, ssdBytes: 40 * GiB, live: false }

function publish(hostUuid: string, extra: Record<string, JsonValue>): void {
    getModularBridgeState().handleNotification({
        source: 'broker',
        method: 'discovery:nodes-changed',
        params: [
            {
                hostUuid,
                discoveryRecordId: `record:${hostUuid}`,
                identityVerification: 'pinned',
                name: hostUuid,
                ipAddress: '192.0.2.40',
                port: 14318,
                models: ['huge'],
                modelsByEngine: { magnitude: ['huge'] },
                loadedByEngine: { magnitude: [] },
                ...extra
            }
        ]
    })
}

function magnitudeModels(nodeId: string) {
    return getModularBridgeState()
        .getEngineInitialState()
        .models.find(entry => entry.nodeId === nodeId && entry.engineType === 'magnitude')?.models
}

describe('model placement', () => {
    it('reaches the model rows of a node whose engine reports it', () => {
        publish('placed', { placementByEngine: { magnitude: { huge: { ...placement } } } })
        expect(magnitudeModels('placed')).toMatchObject([{ name: 'huge', placement }])
    })

    it('updates when only the placement changes', () => {
        publish('replaced', {})
        expect(magnitudeModels('replaced')?.[0].placement).toBeUndefined()
        vi.mocked(emitBridgePush).mockClear()

        publish('replaced', { placementByEngine: { magnitude: { huge: { ...placement } } } })

        expect(magnitudeModels('replaced')).toMatchObject([{ name: 'huge', placement }])
        expect(emitBridgePush).toHaveBeenCalledWith(
            'engines:state-changed',
            expect.objectContaining({ nodeId: 'replaced', engineType: 'magnitude' })
        )
    })

    it('is a plan until the engine says the weights are there now', () => {
        const amounts = { vramBytes: 24 * GiB, ramBytes: 90 * GiB, ssdBytes: 40 * GiB }
        publish('running', { placementByEngine: { magnitude: { huge: amounts } } })
        expect(magnitudeModels('running')?.[0].placement).toEqual(placement)

        // The same amounts, so only the flag tells the two apart.
        vi.mocked(emitBridgePush).mockClear()
        publish('running', {
            placementByEngine: { magnitude: { huge: { ...amounts, live: true } } }
        })
        expect(magnitudeModels('running')?.[0].placement).toEqual({ ...placement, live: true })
        expect(emitBridgePush).toHaveBeenCalledWith(
            'engines:state-changed',
            expect.objectContaining({ nodeId: 'running', engineType: 'magnitude' })
        )
        expect(placementStatus(placement).label).toBe('Planned')
        expect(placementStatus({ ...placement, live: true }).label).toBe('Now')
    })

    it('draws only the places that hold part of the model', () => {
        expect(placementSegments(placement).map(({ label }) => label)).toEqual([
            'VRAM',
            'RAM',
            'SSD'
        ])
        expect(
            placementSegments({ vramBytes: 1, ramBytes: 0, ssdBytes: 0, live: true }).map(
                ({ label }) => label
            )
        ).toEqual(['VRAM'])
    })
})

describe('node storage', () => {
    it('reaches the topology and the metrics, with an idle drive apart from an unmeasured one', () => {
        const publishStorage = (rate: Record<string, JsonValue>, observedAt: number) => {
            vi.mocked(emitBridgePush).mockClear()
            publish('stored', {
                info: {
                    hostUuid: 'stored',
                    GPUs: [],
                    observedAt,
                    storage: { total_bytes: 4000, free_bytes: 450, ...rate }
                }
            })
            const pushed = vi
                .mocked(emitBridgePush)
                .mock.calls.find(([channel]) => channel === 'metrics:update')
            return pushed?.[1]
        }

        expect(publishStorage({ read_bytes_per_second: 0 }, 1000)).toMatchObject({
            current: { storage: { freeBytes: 450, readBytesPerSecond: 0 } }
        })
        expect(publishStorage({}, 2000)).toMatchObject({
            current: { storage: { freeBytes: 450, readBytesPerSecond: null } }
        })
        expect(getModularBridgeState().getNodesInitial().nodes.stored.topology.storage).toEqual([
            { name: 'Home drive', capacity: 4000 }
        ])
    })

    it('is described only when both the space and the total are known', () => {
        const drives = [{ name: 'Home drive', capacity: 4 * GiB }]
        const reading = { freeBytes: GiB, readBytesPerSecond: null }
        expect(formatStorage(drives, reading)).toBe('1 GB free / 4 GB')
        expect(formatStorage(drives, undefined)).toBeNull()
        expect(formatStorage([], reading)).toBeNull()
    })
})

describe('node chart', () => {
    const topology = {
        cpu: { model: 'CPU', cores: 8, threads: 8 },
        gpus: [{ id: 'gpu', name: 'GPU', vramTotal: 1 }],
        ram: 128 * GiB,
        storage: []
    }

    it('shows RAM inside the GPU rings', () => {
        const rings = buildRadialChartMetrics(topology, undefined)
        expect(rings).toHaveLength(3)
        expect(rings[2].color).toBe(CHART_COLORS.MEMORY)
    })

    it('leaves RAM out until the node reports it', () => {
        expect(buildRadialChartMetrics({ ...topology, ram: 0 }, undefined)).toHaveLength(2)
    })
})
