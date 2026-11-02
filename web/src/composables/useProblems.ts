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

import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { useQuery } from '@tanstack/vue-query'
import { useI18n } from 'vue-i18n'
import { CircleX, HardDrive, ImageOff, PlugZap, RefreshCw, ShieldAlert, Trash2, Undo2, WifiOff } from '@lucide/vue'
import type { Component } from 'vue'
import { listProblems, problemKeys } from '@/api/problems'
import { useSession } from '@/composables/useSession'
import type { Problem, ProblemKind } from '@/api/problems'

// DisplayProblem is one API problem prepared for a row: the icon and tag the console renders it
// with, and where clicking it goes. Everything else — what is wrong, how bad it is, since when — is
// the controller's answer and is passed through untouched. The browser no longer decides what a
// problem is; ui/dashboard.md makes that the projection's job so that the sidebar count, the
// dashboard list and the node badges cannot disagree with each other.
export interface DisplayProblem {
  id: string
  icon: Component
  severity: Problem['severity']
  title: string
  detail: string
  kind: string
  // When the problem started, if the projection dates it; an offline agent's is its last contact.
  since: string | null
  lastContact: boolean
  // Null when the row has nowhere this reader may go; the row then renders as plain text.
  navigate: (() => void) | null
}

const KIND_ICONS: Record<ProblemKind, Component> = {
  replica_deficit: CircleX,
  task_failed: CircleX,
  rollback_active: Undo2,
  container_unhealthy: ShieldAlert,
  container_restarting: RefreshCw,
  agent_offline: WifiOff,
  // The session is up, so not WifiOff: what is unreachable is the Docker daemon behind the agent.
  agent_degraded: PlugZap,
  image_refresh_failed: ImageOff,
  registry_auth_failed: ImageOff,
  registry_check_failed: ImageOff,
  prune_failed: Trash2,
  node_disk_pressure: HardDrive,
}

type Translate = (key: string) => string

// The tag pill each kind renders with. Every key is written out at its own call site rather than
// interpolated from the kind: a key assembled at runtime is one no linter can check and no
// translator can find. The switch is exhaustive over the API enum, so a kind added upstream fails
// typecheck here instead of rendering a raw snake_case token at an operator.
// fallow-ignore-next-line complexity
function kindLabel(kind: ProblemKind, t: Translate): string {
  switch (kind) {
    case 'replica_deficit': return t('dashboard.page.problemKind.replicaDeficit')
    case 'task_failed': return t('dashboard.page.problemKind.taskFailed')
    case 'rollback_active': return t('dashboard.page.problemKind.rollbackActive')
    case 'container_unhealthy': return t('dashboard.page.problemKind.containerUnhealthy')
    case 'container_restarting': return t('dashboard.page.problemKind.containerRestarting')
    case 'agent_offline': return t('dashboard.page.problemKind.agentOffline')
    case 'agent_degraded': return t('dashboard.page.problemKind.agentDegraded')
    case 'image_refresh_failed': return t('dashboard.page.problemKind.imageRefreshFailed')
    case 'registry_auth_failed': return t('dashboard.page.problemKind.registryAuthFailed')
    case 'registry_check_failed': return t('dashboard.page.problemKind.registryCheckFailed')
    case 'prune_failed': return t('dashboard.page.problemKind.pruneFailed')
    case 'node_disk_pressure': return t('dashboard.page.problemKind.nodeDiskPressure')
  }
}

// problemRoute is where a row takes the operator: the surface that shows the thing that is wrong,
// not a filtered list of problems. An offline or degraded agent goes to its node, because the node
// page is where its disabled actions and its heartbeat are (ui/dashboard.md). An agent bound to no
// node — Docker unreachable since its first start, so no node row exists — goes to Settings > Agents
// instead: it is the only surface listing that agent, and it shows the agent's last error. That
// section is admin-only, so for a viewer such a row goes nowhere.
function problemRoute(problem: Problem, isAdmin: boolean): string | null {
  switch (problem.targetType) {
    case 'service':
      return `/workloads/${problem.targetId}`
    case 'compose_service':
      return `/workloads/${encodeURIComponent(problem.targetId)}`
    case 'container':
      return `/containers/${problem.targetId}`
    case 'node':
      return `/nodes/${problem.targetId}`
    case 'agent':
      // An agent has no page of its own; the node it runs on is what an operator acts on.
      if (problem.nodeId) return `/nodes/${problem.nodeId}`
      return isAdmin ? '/settings?section=agents' : null
    case 'job':
      return `/maintenance/${encodeURIComponent(problem.targetId)}`
    case 'image':
      // Filtered to the image, the palette's shape: the full tab would leave the operator to find it.
      return `/resources/images?q=${encodeURIComponent(problem.targetId)}`
  }
}

export function useProblems() {
  const router = useRouter()
  const { t } = useI18n()
  const { isAdmin } = useSession()

  const { data, isPending, isError } = useQuery({
    queryKey: problemKeys.list(),
    queryFn: ({ signal }) => listProblems(signal),
    // The event stream invalidates this on anything that announces itself, which is most of what
    // the projection reads. Disk telemetry is the exception: it rides the agent heartbeat and
    // publishes no event, so on a quiet cluster a node crossing its threshold would otherwise reach
    // the always-mounted sidebar badge only when something unrelated happened to fire. A bounded
    // poll puts a ceiling on that; it is a backstop, not the mechanism.
    refetchInterval: 60_000,
  })

  const items = computed<Problem[]>(() => data.value?.items ?? [])

  function navigateTo(path: string | null): DisplayProblem['navigate'] {
    return path ? () => { void router.push(path) } : null
  }

  const problems = computed<DisplayProblem[]>(() =>
    items.value.map((problem) => ({
      id: problem.id,
      icon: KIND_ICONS[problem.kind],
      severity: problem.severity,
      title: problem.title,
      detail: problem.detail,
      kind: kindLabel(problem.kind, t),
      since: problem.since ?? null,
      lastContact: problem.kind === 'agent_offline',
      navigate: navigateTo(problemRoute(problem, isAdmin.value)),
    })),
  )

  return {
    problems,
    items,
    isPending,
    isError,
    // total is the projection's own count rather than the length of what was rendered: the two are
    // the same today, and keeping the server's number is what stops a future cap on the list from
    // quietly shrinking the sidebar badge.
    count: computed(() => data.value?.total ?? 0),
  }
}

// useNodeDiskPressure reports the disk-pressure problem for one node, so a node surface renders the
// same verdict the dashboard does. The thresholds live in controller config and are deliberately
// not duplicated here: a badge computed from a percentage the browser compared itself would drift
// from the row the operator sees on the dashboard the moment an operator retunes them.
export function useNodeDiskPressure() {
  const { items } = useProblems()

  const byNode = computed(() => {
    const map = new Map<string, Problem>()
    for (const problem of items.value) {
      if (problem.kind === 'node_disk_pressure' && problem.nodeId) {
        map.set(problem.nodeId, problem)
      }
    }

    return map
  })

  return {
    severityFor: (nodeId: string): Problem['severity'] | undefined => byNode.value.get(nodeId)?.severity,
  }
}
