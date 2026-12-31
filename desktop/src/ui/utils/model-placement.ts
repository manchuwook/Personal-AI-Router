// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

import type { ModelPlacement } from '@/shared/types/engines'
import { CHART_COLORS } from '@/ui/constants/colors'
import { getVramColor } from '@/ui/utils/colors'

interface PlacementSegment {
    label: 'VRAM' | 'RAM' | 'SSD'
    bytes: number
    color: string
}

/** Whether a model's split is what it uses now, and what that means. */
export function placementStatus({ live }: ModelPlacement): { label: string; title: string } {
    return live
        ? { label: 'Now', title: "Where this model's weights are now" }
        : { label: 'Planned', title: "Where this model's weights are planned to go when it runs" }
}

/** The places that hold part of a model, fastest first, in the node chart's colors. */
export function placementSegments(placement: ModelPlacement): PlacementSegment[] {
    const segments: PlacementSegment[] = [
        { label: 'VRAM', bytes: placement.vramBytes, color: getVramColor(0) },
        { label: 'RAM', bytes: placement.ramBytes, color: CHART_COLORS.MEMORY },
        { label: 'SSD', bytes: placement.ssdBytes, color: CHART_COLORS.STORAGE }
    ]
    return segments.filter(segment => segment.bytes > 0)
}
