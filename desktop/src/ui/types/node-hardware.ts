// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

export type GpuInfo = {
    id: string
    name: string
    // hliId: string;
    vramTotal: number
    vramTotalFormatted: string
    vramUsageFormatted: string
    vramUsage: number // percentage
    usage: number // percentage
    usageColor: string
    vramColor: string
}

export type CpuFallbackInfo = {
    model: string
    usage: number // percentage 0-100
    usageColor: string
}

/** RAM and storage lines of the node chart's tooltip. Null when not reported. */
export type SystemInfo = {
    memory: string | null
    storage: string | null
}
