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
import { auditKeys, listAuditEvents, type AuditEvent } from '@/api/audit'
import type { Container } from '@/api/containers'

// Capped so a large project does not turn one page load into a request per instance.
const AUDIT_INSTANCE_CAP = 5
const ACTIVITY_LIMIT = 5

/**
 * The Runhold actions recorded against a container-backed workload, newest first.
 *
 * Audit is per target, and these workloads' actions land on two kinds of target: a restart or stop
 * on the container it ran against, a digest refresh on the workload itself (the `cmp_…` or
 * standalone id). Both are read, so a refresh shows in Recent activity and Last action, and keeps
 * showing after it replaced the container it was recorded next to.
 */
export function useWorkloadAuditEvents(
  workloadId: MaybeRefOrGetter<string>,
  instances: MaybeRefOrGetter<readonly Container[]>,
) {
  const containerIds = computed(() =>
    toValue(instances).slice(0, AUDIT_INSTANCE_CAP).map((c) => c.containerId),
  )

  const { data } = useQuery({
    queryKey: computed(() => auditKeys.workloadInstances(toValue(workloadId), containerIds.value)),
    queryFn: async ({ signal }) => {
      const targets = [toValue(workloadId), ...containerIds.value]
      const pages = await Promise.all(
        targets.map((id) => listAuditEvents({ targetId: id, limit: ACTIVITY_LIMIT }, signal)),
      )

      return pages.flatMap((page) => page.events)
    },
    enabled: computed(() => !!toValue(workloadId)),
  })

  return computed<AuditEvent[]>(() => {
    const byOperation = new Map((data.value ?? []).map((event) => [event.operationId, event]))

    return [...byOperation.values()]
      .sort((a, b) => b.startedAt.localeCompare(a.startedAt))
      .slice(0, ACTIVITY_LIMIT)
  })
}
