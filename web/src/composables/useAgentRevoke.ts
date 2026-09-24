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
import { useToast } from '@/composables/useToast'
import { agentKeys, type Agent } from '@/api/agents'
import { revokeAgent } from '@/api/mutations'
import { errorMessage } from '@/api/errors'

/** Settings → Agents revocation: the confirmation's target and copy, and the request it confirms. */
export function useAgentRevoke() {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const toast = useToast()

  // The agent an admin has asked to revoke, held until the confirmation is answered.
  const revokeTarget = ref<Agent | null>(null)

  // The agent whose revocation is in flight, not a section-wide flag: one confirm must not disable
  // every other row's action.
  const revokingAgentId = ref<string | null>(null)

  // The blast radius, stated as consequences rather than as a warning: what stops, what does not,
  // and what it takes to undo it. Nothing here touches a deployment — the containers and services on
  // that host keep running exactly as declared, which is why that step is the one set in bold.
  const revokeSteps = computed(() => [
    { text: t('settings.agents.revokeNoteSession') },
    { text: t('settings.agents.revokeNoteStale') },
    { lead: t('settings.agents.revokeNoteIacLead'), text: t('settings.agents.revokeNoteIac') },
    { text: t('settings.agents.revokeNoteReenroll') },
    { text: t('settings.agents.revokeNoteAudit') },
  ])

  async function confirmRevoke() {
    const target = revokeTarget.value
    if (!target) return

    // Closed before the request: the confirmation has been given, and the outcome is a toast rather
    // than a dialog left hanging over the table.
    revokeTarget.value = null
    revokingAgentId.value = target.agentId

    try {
      await revokeAgent(target.agentId)
      toast.success(t('toast.agentRevoked', { hostname: target.hostname }), {
        actionLabel: t('common.action.viewInActivity'),
        actionTo: '/activity',
      })
    }
    catch (err) {
      toast.error(errorMessage(err, t('toast.agentRevokeFailed')))
    }
    finally {
      revokingAgentId.value = null
      // Refetched either way: a 409 means someone else revoked it first, and the list is what says
      // so rather than this client's guess.
      void queryClient.invalidateQueries({ queryKey: agentKeys.all })
    }
  }

  return { revokeTarget, revokingAgentId, revokeSteps, confirmRevoke }
}
