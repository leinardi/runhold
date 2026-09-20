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

import { computed, ref, toValue, type MaybeRefOrGetter } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { agentReadKeys } from '@/api/agentReads'
import { errorMessage as messageOf } from '@/api/errors'
import { inspectContainer } from '@/api/containers'
import { inspectNode } from '@/api/nodes'
import { inspectService } from '@/api/services'
import { getTask, taskKeys } from '@/api/tasks'
import { useJsonInspect } from '@/composables/useJsonInspect'

/** What the runtime drawer's Inspect tab can be pointed at. */
export type RuntimeTargetType = 'service' | 'container' | 'node' | 'task'

/** An inspect document as the tab renders it: JSON, of a shape the drawer does not interpret. */
type InspectDocument = Record<string, unknown>

/**
 * Which cache entry a target's inspect document belongs in.
 *
 * A service, container or node inspect costs an agent round trip, so it is keyed under
 * `agentReadKeys` — that root is deliberately outside every list root, because a key nested under
 * one would be refetched by each inventory invalidation, dragging a node round trip along with it.
 * A task is different in kind: it is persisted inventory the controller already holds, so it reads
 * through the canonical `taskKeys.detail` rather than gaining a second key family that would cache
 * the same document twice and let the two copies disagree.
 */
function inspectQueryKey(type: RuntimeTargetType, id: string): readonly unknown[] {
  if (type === 'service') return agentReadKeys.inspectService(id)
  if (type === 'node') return agentReadKeys.inspectNode(id)
  if (type === 'task') return taskKeys.detail(id)

  return agentReadKeys.inspectContainer(id)
}

/**
 * The inverse of inspectQueryKey: which target a key names.
 *
 * The fetcher reads its target from the key it was handed rather than from the live props, so the
 * document it writes is always the document that entry is for. Reading the props instead leaves
 * only TanStack's cancel-on-key-change standing between a slow fetch and another target's cache
 * entry — one that `useContainerInspectFacts` and `ContainerWorkloadDetail` also read from.
 */
function targetFromKey(key: readonly unknown[]): { type: RuntimeTargetType; id: string } {
  const id = String(key[key.length - 1])
  if (key[0] === taskKeys.all[0]) return { type: 'task', id }

  return { type: key[2] as RuntimeTargetType, id }
}

function fetchInspect(type: RuntimeTargetType, id: string, signal: AbortSignal): Promise<InspectDocument> {
  if (type === 'service') return inspectService(id, signal)
  if (type === 'node') return inspectNode(id, signal)
  if (type === 'task') return getTask(id, signal) as Promise<InspectDocument>

  return inspectContainer(id, signal)
}

/**
 * The drawer's Inspect tab, as a cached read with a diff against this target's previous reading.
 *
 * **Cache.** One entry per target, keyed as `inspectQueryKey` describes. The query runs only while
 * the drawer is open *and* the Inspect tab is the one on screen: this component is mounted on every
 * card of a list page, so a read that ignored either condition would put an agent round trip behind
 * every row. Each reading is taken fresh: the query states `staleTime: 0` rather than inheriting
 * the app's 30-second default, so returning to the tab asks the agent again instead of showing
 * what it said up to half a minute ago — and a reading that has not changed is the only reason the
 * diff stays empty. Because the documents are cached per target, an answer that arrives after the
 * drawer has moved on lands in the entry it was asked for and cannot replace the one on screen.
 *
 * **Diff.** The diff compares two readings of *one* target. The reading being replaced is captured
 * inside the fetcher, where the key it belongs to is unambiguous, and is offered as the diff's
 * left-hand side only while that key is still the one on screen. Reading it from the query's
 * exposed data instead would diff across targets: for a tick after the drawer moves on, that data
 * is still the document of the target it left.
 */
export function useRuntimeInspect(input: {
  open: MaybeRefOrGetter<boolean>
  /** True while the Inspect tab is the one showing. */
  active: MaybeRefOrGetter<boolean>
  targetType: MaybeRefOrGetter<RuntimeTargetType>
  targetId: MaybeRefOrGetter<string>
}) {
  const { t } = useI18n()
  const open = computed(() => toValue(input.open))
  const active = computed(() => toValue(input.active))
  const targetType = computed(() => toValue(input.targetType))
  const targetId = computed(() => toValue(input.targetId))

  const queryKey = computed(() => inspectQueryKey(targetType.value, targetId.value))
  const keyId = computed(() => JSON.stringify(queryKey.value))
  const queryClient = useQueryClient()

  // The reading a fetch replaced, and the key it was a reading of.
  const replaced = ref<{ keyId: string; document: InspectDocument } | null>(null)

  const { data, error, isLoading } = useQuery({
    queryKey,
    queryFn: async ({ signal, queryKey: key }) => {
      const target = targetFromKey(key)
      const fetched = await fetchInspect(target.type, target.id, signal)
      const prior = queryClient.getQueryData<InspectDocument>(key)
      if (prior && JSON.stringify(prior) !== JSON.stringify(fetched)) {
        replaced.value = { keyId: JSON.stringify(key), document: prior }
      }

      return fetched
    },
    enabled: computed(() => open.value && active.value && !!targetId.value),
    // Both stated rather than inherited from main.ts. A 30-second stale time would leave a return
    // to this tab showing the previous reading without asking the agent, and the two retries would
    // spend a second and a half in the spinner before a refusal is reported at all — a drawer the
    // operator opened to see the current document should say so at once.
    staleTime: 0,
    retry: false,
  })

  // isLoading is TanStack's "pending and fetching": the spinner stands in for a document, so it
  // shows only while there is none to show. A refetch of a target already on screen leaves the
  // previous reading up until the new one lands, which is also what makes the diff visible the
  // moment it appears.
  const errorMessage = computed(() => (error.value ? messageOf(error.value, t('drawer.inspect.loadError')) : null))

  const previous = computed(() => (replaced.value?.keyId === keyId.value ? replaced.value.document : null))

  const { hasDiff, diffLines } = useJsonInspect(previous, computed(() => data.value ?? null))

  return { inspectDocument: computed(() => data.value ?? null), isLoading, errorMessage, hasDiff, diffLines }
}
