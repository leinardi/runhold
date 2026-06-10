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
