/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

import { computed, toValue } from 'vue'
import type { MaybeRefOrGetter } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { listNodes, nodeKeys } from '@/api/nodes'

export function useNodeHostname(
  nodeId: MaybeRefOrGetter<string | null | undefined>,
  fallback?: MaybeRefOrGetter<string | null | undefined>,
) {
  const { data: nodes } = useQuery({
    queryKey: nodeKeys.list(),
    queryFn: ({ signal }) => listNodes({}, signal),
  })

  const hostname = computed<string | null>(() => {
    const id = toValue(nodeId)
    if (!id) return toValue(fallback) ?? null
    const node = nodes.value?.find((n) => n.nodeId === id)
    return node?.hostname ?? toValue(fallback) ?? id.slice(0, 12)
  })

  return { hostname }
}
