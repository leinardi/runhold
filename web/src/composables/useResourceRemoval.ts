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

import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQueryClient } from '@tanstack/vue-query'
import { agentReadKeys } from '@/api/agentReads'
import { deleteConfig, deleteNetwork, deleteSecret, deleteVolume } from '@/api/mutations'
import { configKeys, networkKeys, secretKeys } from '@/api/swarmResources'
import { volumeKeys } from '@/api/volumes'
import { useToast } from '@/composables/useToast'
import type { components } from '@/api/types.gen'

type SafeToRemove = components['schemas']['SafeToRemove']
type Consumer = components['schemas']['ResourceConsumer']

export type ResourceKind = 'network' | 'volume' | 'config' | 'secret'

/** RemovalTarget is everything the preflight needs to describe one pending removal. */
export interface RemovalTarget {
  kind: ResourceKind
  /** id is what the endpoint addresses: a Docker ID, or a volume name. */
  id: string
  name: string
  /** agentId is required for volumes, whose identity is (name, node), and unused otherwise. */
  agentId?: string | null
  /** nodeName names the machine a node-scoped removal lands on, for the scope line. */
  nodeName?: string | null
  scope: 'cluster' | 'node'
  usedBy: Consumer[]
  safeToRemove: SafeToRemove
  unknownReason?: string | null
  /**
   * Why this removal cannot proceed, phrased for the preflight, or null when nothing blocks. The
   * dialog shows it and disables the confirm — the operator still sees the consumers and the
   * reason, which is the point of opening the preflight for a blocked resource at all.
   */
  blockedReason: string | null
  /** protectedByLabel is the runhold.prune.protect block, which an admin may override. */
  protectedByLabel: boolean
  lastSeenUsedAt?: string | null
}

/**
 * useResourceRemoval owns the state behind the dangerous-action preflight for resource removal:
 * which resource is pending, and what happens when the operator confirms.
 *
 * It exists as a composable rather than inline page state because the same preflight has to serve
 * four resource kinds whose endpoints differ, and the page already carries enough.
 */
export function useResourceRemoval() {
  const { t } = useI18n()
  const toast = useToast()
  const queryClient = useQueryClient()

  const target = ref<RemovalTarget | null>(null)
  const submitting = ref(false)

  const isOpen = computed(() => target.value !== null)

  function open(next: RemovalTarget): void {
    target.value = next
  }

  function close(): void {
    target.value = null
  }

  async function confirm(override: boolean): Promise<void> {
    const pending = target.value
    if (!pending || submitting.value) return

    submitting.value = true

    try {
      await dispatchRemoval(pending, override)
      toast.success(t('resources.removal.accepted', { name: pending.name }))
      await invalidate(pending.kind)
      evictInspect(pending)
      close()
    } catch (err) {
      // The server re-validates everything the client checked, so a refusal here is a real answer
      // about the resource — surfaced verbatim rather than replaced with a generic failure.
      toast.error(err instanceof Error ? err.message : t('resources.removal.failed'))
    } finally {
      submitting.value = false
    }
  }

  async function dispatchRemoval(pending: RemovalTarget, override: boolean): Promise<void> {
    switch (pending.kind) {
      case 'network':
        await deleteNetwork(pending.id, override)
        return
      case 'volume':
        await deleteVolume(pending.id, pending.agentId ?? '', override)
        return
      case 'config':
        await deleteConfig(pending.id, override)
        return
      case 'secret':
        await deleteSecret(pending.id, override)
        return
    }
  }

  async function invalidate(kind: ResourceKind): Promise<void> {
    const keys = {
      network: networkKeys.all,
      volume: volumeKeys.all,
      config: configKeys.all,
      secret: secretKeys.all,
    }[kind]

    await queryClient.invalidateQueries({ queryKey: keys })
  }

  // The inspect sits under agentReadKeys, outside the list roots invalidate() clears, so it has to
  // go explicitly — otherwise an object recreated with the same identity inside the stale window
  // would be shown the removed one's document. Removed, not invalidated: there is nothing to
  // refetch.
  function evictInspect(pending: RemovalTarget): void {
    const key = {
      network: () => agentReadKeys.inspectNetwork(pending.id),
      volume: () => agentReadKeys.inspectVolume(pending.agentId ?? '', pending.id),
      config: () => agentReadKeys.inspectConfig(pending.id),
      secret: () => agentReadKeys.inspectSecret(pending.id),
    }[pending.kind]()

    queryClient.removeQueries({ queryKey: key })
  }

  return { target, isOpen, submitting, open, close, confirm }
}
