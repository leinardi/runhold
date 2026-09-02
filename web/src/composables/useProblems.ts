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
import { CircleX, ImageOff, Trash2, Undo2, WifiOff } from '@lucide/vue'
import { formatRelative } from '@/composables/useTimeFormat'
import { serviceKeys, listServices } from '@/api/services'
import type { Service } from '@/api/services'
import { agentKeys, listAgents } from '@/api/agents'
import type { Agent } from '@/api/agents'
import { imageKeys, listImages, listFailedImageRefreshHistory } from '@/api/images'
import type { Image, RefreshHistoryList } from '@/api/images'
import { listJobs, maintenanceKeys } from '@/api/maintenance'
import type { Job } from '@/api/maintenance'
import { isActiveRollback } from '@/lib/serviceStatus'

type Problem = {
  icon: typeof WifiOff
  severity: 'danger' | 'warn'
  title: string
  detail: string
  kind: string
  navigate: () => void
}

// fallow-ignore-next-line complexity
function serviceProblem(svc: Service, navigate: (id: string) => void): Problem | undefined {
  const isJob = svc.mode === 'replicated-job' || svc.mode === 'global-job'
  const desired = svc.replicasDesired ?? 0
  const running = svc.replicasRunning ?? 0
  const hasDeficit = !isJob && desired > 0 && running < desired
  const rollbackPhase = svc.forensics?.rollbackPhase

  if (isActiveRollback(svc)) {
    const deficitDetail = hasDeficit ? ` · ${running}/${desired} replicas running` : ''
    return {
      icon: Undo2,
      severity: 'danger',
      title: svc.name,
      detail: `rollback ${rollbackPhase}${deficitDetail}`,
      kind: `rollback ${rollbackPhase}`,
      navigate: () => navigate(svc.serviceId),
    }
  }

  if (!hasDeficit) return undefined
  const failureReason = svc.forensics?.failures?.[0]?.reason
  return {
    icon: CircleX,
    severity: 'danger',
    title: svc.name,
    detail: `${running}/${desired} replicas running${failureReason ? ` · ${failureReason}` : ''}`,
    kind: 'replica deficit',
    navigate: () => navigate(svc.serviceId),
  }
}

function serviceProblems(services: Service[], navigate: (id: string) => void): Problem[] {
  return services.map((svc) => serviceProblem(svc, navigate)).filter((problem) => problem !== undefined)
}

function agentOfflineProblems(agents: Agent[], navigate: (nodeId?: string | null) => void): Problem[] {
  return agents
    .filter((a) => a.status === 'offline')
    .map((a) => ({
      icon: WifiOff,
      severity: 'warn' as const,
      title: a.displayName || a.hostname,
      detail: a.lastSeenAt ? `agent offline · last contact ${formatRelative(a.lastSeenAt)}` : 'agent offline',
      kind: 'agent offline',
      navigate: () => navigate(a.nodeId),
    }))
}

// fallow-ignore-next-line complexity
function pruneFailureProblem(job: Job, navigate: (name: string) => void): Problem | undefined {
  const run = job.lastRun
  if (job.type !== 'prune' || !run || (run.status !== 'failed' && run.status !== 'partial')) return undefined
  const failed = run.summary?.failed
  const age = ` · ${formatRelative(run.startedAt)}`
  return {
    icon: Trash2,
    severity: run.status === 'failed' ? 'danger' : 'warn',
    title: job.name,
    detail: failed
      ? `prune ${run.status} · ${failed} target${failed === 1 ? '' : 's'} failed${age}`
      : `prune ${run.status}${age}`,
    kind: 'prune failure',
    navigate: () => navigate(job.name),
  }
}

function pruneFailureProblems(jobs: Job[], navigate: (name: string) => void): Problem[] {
  return jobs.map((job) => pruneFailureProblem(job, navigate)).filter((problem) => problem !== undefined)
}

function imageAuthFailedProblems(images: Image[], navigate: () => void): Problem[] {
  return images
    .filter((img) => img.updateState === 'auth-failed')
    .map((img) => ({
      icon: ImageOff,
      severity: 'warn' as const,
      title: img.imageRef,
      detail: img.failureDetail ?? 'registry auth failed',
      kind: 'registry auth failed',
      navigate,
    }))
}

function imageRegistryErrorProblems(images: Image[], navigate: () => void): Problem[] {
  const errorStates = ['forbidden', 'registry-error', 'manifest-mismatch', 'no-credential']
  return images
    .filter((img) => img.updateState != null && errorStates.includes(img.updateState))
    .map((img) => ({
      icon: ImageOff,
      severity: 'warn' as const,
      title: img.imageRef,
      detail: img.failureDetail ?? `registry check failed (${img.updateState})`,
      kind: `registry check failed (${img.updateState})`,
      navigate,
    }))
}

// refreshFailureUpdateState mirrors internal/imagecheck.FailureState: a refresh-history entry
// records a failureClass (the image_update_history / RefreshRun outcome vocabulary), while
// current image state is reported as an updateState — different vocabularies for the same
// underlying registry problem. Mapping lets the caller tell "the history entry documents the same
// problem the image currently has" apart from "the history entry is for something else / stale".
function refreshFailureUpdateState(failureClass: string | null | undefined): string | undefined {
  switch (failureClass) {
    case 'auth': return 'auth-failed'
    case 'forbidden': return 'forbidden'
    case 'manifest_mismatch': return 'manifest-mismatch'
    case 'no_credential': return 'no-credential'
    case 'not_found':
    case 'rate_limited':
    case 'tls':
    case 'transport':
      return 'registry-error'
    default:
      return undefined
  }
}

// This feed lists every refresh that needs looking at, which since the outcome vocabulary grew is
// no longer only the failures. A `timeout` is precisely the case where Runhold cannot say the
// refresh failed — it may well have taken effect — and a `partial` half-landed, so both get their
// own words rather than being announced as failures on the one surface an operator reads first.
function refreshOutcomeKind(outcome: string): string {
  switch (outcome) {
    case 'partial': return 'refresh partially applied'
    case 'timeout': return 'refresh outcome unknown'
    default: return 'refresh failed'
  }
}

function refreshOutcomeDetail(
  outcome: string,
  failureClass: string | null | undefined,
  failureDetail: string | null | undefined,
): string {
  // A timeout is the one outcome whose recorded detail is the mechanical text that produced it
  // ("agent action timed out"), which is exactly what does not tell an operator what they need to
  // know — that the refresh may have taken effect anyway. Everywhere else the recorded detail is
  // the specific one and wins.
  if (outcome === 'timeout') return 'the refresh may or may not have taken effect'
  if (failureDetail) return failureDetail
  if (outcome === 'partial') return 'some instances refreshed and some did not'
  return `digest refresh failed (${failureClass ?? 'unknown'})`
}

function imageRefreshFailureProblems(
  history: RefreshHistoryList | undefined,
  navigate: () => void,
): { problems: Problem[]; refs: Map<string, Set<string | undefined>> } {
  if (!history) return { problems: [], refs: new Map() }
  const seen = new Set<string>()
  // Maps imageRef to the set of equivalent updateStates seen across every history entry for that
  // ref, so the caller can suppress a current registry-check problem only when it is one of the
  // *same* failures a refresh attempt hit. A Set, not a single value: multiple services can share
  // one imageRef with different failure classes, and a single-value map would let whichever
  // service's entry is processed last silently overwrite the others — making suppression depend
  // on history ordering rather than on what actually failed.
  const refs = new Map<string, Set<string | undefined>>()
  const problems = history.items
    .filter((run) => {
      // Deduplicated by target, not by service ID: a Compose workload has no service ID, so
      // keying off one would collapse every such run into a single undefined entry and hide all
      // but the first.
      if (seen.has(run.targetId)) return false
      seen.add(run.targetId)

      const states = refs.get(run.imageRef) ?? new Set<string | undefined>()
      states.add(refreshFailureUpdateState(run.failureClass))
      refs.set(run.imageRef, states)

      return true
    })
    .map((run) => {
      const base = refreshOutcomeDetail(run.outcome, run.failureClass, run.failureDetail)
      const detail = run.startedAt ? `${base} · ${formatRelative(run.startedAt)}` : base
      return {
        icon: ImageOff,
        severity: 'warn' as const,
        title: run.imageRef,
        detail,
        kind: refreshOutcomeKind(run.outcome),
        navigate,
      }
    })
  return { problems, refs }
}

export function useProblems() {
  const router = useRouter()

  const { data: servicesData } = useQuery({
    queryKey: serviceKeys.list(),
    queryFn: ({ signal }) => listServices({ limit: 200 }, signal),
  })

  const { data: agentsData } = useQuery({
    queryKey: agentKeys.list(),
    queryFn: ({ signal }) => listAgents(signal),
  })

  const { data: imagesData } = useQuery({
    queryKey: imageKeys.list(),
    queryFn: ({ signal }) => listImages(signal),
  })

  const { data: failedRefreshData } = useQuery({
    queryKey: imageKeys.failedRefreshHistory(),
    queryFn: ({ signal }) => listFailedImageRefreshHistory(signal),
    staleTime: 30_000,
  })

  const { data: jobsData } = useQuery({
    queryKey: maintenanceKeys.jobs(),
    queryFn: ({ signal }) => listJobs(signal),
  })

  const problems = computed<Problem[]>(() => {
    const images = imagesData.value?.items ?? []
    const navigateToImages = () => { void router.push('/resources/images') }

    const { problems: refreshFailures, refs: refreshFailureRefs } =
      imageRefreshFailureProblems(failedRefreshData.value, navigateToImages)

    const nonHistoryImages = images.filter((img) => {
      const historyStates = refreshFailureRefs.get(img.imageRef)
      if (!historyStates) return true
      // Suppress only when the current failure is equivalent to one of the historical ones for
      // this imageRef — a different (or resolved) current state must still surface as its own
      // problem, regardless of what other services sharing this ref have failed with.
      return !historyStates.has(img.updateState ?? undefined)
    })

    return [
      ...serviceProblems(
        servicesData.value?.items ?? [],
        (id) => { void router.push(`/workloads/${id}`) },
      ),
      ...agentOfflineProblems(
        agentsData.value ?? [],
        (nodeId) => { void router.push(nodeId ? `/nodes/${nodeId}` : '/nodes') },
      ),
      ...imageAuthFailedProblems(nonHistoryImages, navigateToImages),
      ...imageRegistryErrorProblems(nonHistoryImages, navigateToImages),
      ...refreshFailures,
      ...pruneFailureProblems(
        jobsData.value?.items ?? [],
        (name) => { void router.push(`/maintenance/${encodeURIComponent(name)}`) },
      ),
    ]
  })

  return { problems, count: computed(() => problems.value.length) }
}
