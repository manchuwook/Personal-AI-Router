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

/** The places that hold part of a model, fastest first, in the node chart's colors. */
export function placementSegments(placement: ModelPlacement): PlacementSegment[] {
    const segments: PlacementSegment[] = [
        { label: 'VRAM', bytes: placement.vramBytes, color: getVramColor(0) },
        { label: 'RAM', bytes: placement.ramBytes, color: CHART_COLORS.MEMORY },
        { label: 'SSD', bytes: placement.ssdBytes, color: CHART_COLORS.STORAGE }
    ]
    return segments.filter(segment => segment.bytes > 0)
}
