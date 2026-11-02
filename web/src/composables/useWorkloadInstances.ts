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

import { computed, toValue, type MaybeRefOrGetter } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { containerKeys, getContainer, listContainers, type Container } from '@/api/containers'
import type { ComposeIdentity, StandaloneIdentity } from '@/lib/workloadId'
import { isComposeOneOff } from '@/lib/composeOneOff'

/**
 * The containers backing a container-backed workload — a Compose service's members, or the one
 * container a standalone workload *is*.
 *
 * Both the workload detail page's action bar and its container section grid need this list, one
 * level apart in the tree. They read it through the same `containerKeys` entries, so the second
 * one to mount shares the first's cache and concurrent fetches deduplicate. That is not the same
 * as one request: `main.ts` sets `staleTime: 30_000`, so an observer mounting once the entry has
 * gone stale refetches, and a client built without that default (the page tests) refetches every
 * time.
 *
 * `identity` is null for a Swarm workload, which has no backing-container list — neither query
 * runs and the list is empty.
 */
// A `docker compose run` container shares its service's labels without being one of its instances
// (QA-105): it stays on the Containers page, and is left out here, of the read the page shows and of
// the re-read a run compares against. Filtering only the first would report an existing one-off as
// an instance that appeared during every run.
function members(containers: Container[]): Container[] {
  return containers.filter((container) => !isComposeOneOff(container))
}

export function useWorkloadInstances(
  identity: MaybeRefOrGetter<ComposeIdentity | StandaloneIdentity | null>,
) {
  const current = computed(() => toValue(identity))

  const isCompose = computed(() => current.value?.kind === 'compose')

  // A Compose service is (agent, project, service) — the server filters on all three, because a
  // project name is not unique across nodes and a service name is not unique across projects.
  const listParams = computed(() => {
    const id = current.value

    return id?.kind === 'compose'
      ? { agentId: id.agentId, composeProject: id.project, composeService: id.service }
      : {}
  })

  const { data: composeInstances, isPending: composePending } = useQuery({
    queryKey: computed(() => containerKeys.list(listParams.value)),
    queryFn: ({ signal }) => listContainers(listParams.value, signal),
    enabled: isCompose,
  })

  const standaloneId = computed(() =>
    current.value?.kind === 'standalone' ? current.value.containerId : '',
  )

  const { data: standaloneInstance, isPending: standalonePending } = useQuery({
    queryKey: computed(() => containerKeys.detail(standaloneId.value)),
    queryFn: ({ signal }) => getContainer(standaloneId.value, signal),
    enabled: computed(() => !!standaloneId.value),
  })

  // With no identity neither query is enabled, so nothing is being fetched. Reporting the
  // disabled query's own pending status here would say a list is on its way that no request will
  // ever answer.
  const pending = computed(() => {
    if (!current.value) return false

    return isCompose.value ? composePending.value : standalonePending.value
  })

  const instances = computed<Container[]>(() => {
    if (!current.value) return []
    if (isCompose.value) return members(composeInstances.value?.items ?? [])

    return standaloneInstance.value ? [standaloneInstance.value] : []
  })

  // Re-reads the instance list from the server after a multi-instance run, so the run can say
  // which instances appeared or disappeared while it was working rather than absorbing the change.
  async function refresh(): Promise<Container[]> {
    const id = current.value

    if (!id) return []

    if (id.kind === 'compose') {
      const page = await listContainers(listParams.value)

      return members(page.items)
    }

    const one = await getContainer(id.containerId)

    return one ? [one] : []
  }

  return { instances, pending, refresh }
}
