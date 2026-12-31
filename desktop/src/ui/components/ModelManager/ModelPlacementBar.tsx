// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

import { memo } from 'react'
import { Flex, Stack, Text } from '@nvidia/foundations-react-core'
import type { ModelPlacement } from '@/shared/types/engines'
import { formatBytes } from '@/ui/utils/formatters'
import { placementSegments, placementStatus } from '@/ui/utils/model-placement'

/**
 * How a model's weights are split between GPU memory, RAM and SSD, now or as
 * planned. Every part is named with its size, so the colors are never the only
 * way to tell them apart.
 */
function ModelPlacementBar({ placement }: { placement: ModelPlacement }) {
    const segments = placementSegments(placement)
    if (segments.length === 0) return null
    const status = placementStatus(placement)
    return (
        <div className="min-w-0 ml-4 mr-1" title={status.title}>
            <Stack gap="1">
                <div className="flex w-full h-1 gap-0.5" aria-hidden>
                    {segments.map(({ label, bytes, color }) => (
                        <div
                            key={label}
                            className="h-full rounded-full"
                            style={{ flex: `${bytes} 0 0`, minWidth: 4, backgroundColor: color }}
                        />
                    ))}
                </div>
                <Flex gap="3" wrap="wrap">
                    <Text kind="body/regular/xs" className="text-subtle-color">
                        {status.label}
                    </Text>
                    {segments.map(({ label, bytes, color }) => (
                        <Flex key={label} align="center" gap="1" className="whitespace-nowrap">
                            <span
                                aria-hidden
                                className="inline-block w-1.5 h-1.5 rounded-full"
                                style={{ backgroundColor: color }}
                            />
                            <Text kind="body/regular/xs" className="text-subtle-color">
                                {label} {formatBytes(bytes, 1)}
                            </Text>
                        </Flex>
                    ))}
                </Flex>
            </Stack>
        </div>
    )
}

export default memo(ModelPlacementBar)
