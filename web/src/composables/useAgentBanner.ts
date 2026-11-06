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

import { computed, type ComputedRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { useOfflineAgents } from '@/composables/useOfflineAgents'
import { useSession } from '@/composables/useSession'
import { formatRelative } from '@/composables/useTimeFormat'
import { i18n } from '@/i18n'
import type { Agent } from '@/api/agents'

type BannerSeverity = 'offline' | 'degraded'

export interface AgentBannerState {
  kind: 'single' | 'multiple'
  severity: BannerSeverity
  nodeName: string
  message: string
  lastContact: string | null
  lastError: string | null
  /** Where the banner's link goes, or null when there is nowhere this reader may follow it to. */
  to: string | null
  linkLabel: string
}

// bannerSubject is who the banner names: the one agent, or how many. Offline's plural copy ("are
// offline") needs the noun; degraded's ("agents cannot reach…") already carries it.
function bannerSubject(first: Agent, count: number, severity: BannerSeverity): string {
  if (count === 1) return first.displayName || first.hostname
  return severity === 'offline' ? i18n.global.t('shell.banner.agentCount', { count }) : `${count}`
}

// bannerLastContact is only stated for offline agents. A degraded agent is still heartbeating, so a
// "last contact" beside "cannot reach its Docker daemon" would read as a contradiction.
function bannerLastContact(first: Agent, severity: BannerSeverity): string | null {
  if (severity !== 'offline') return null
  return first.lastSeenAt ? formatRelative(first.lastSeenAt) : i18n.global.t('shell.banner.lastContactUnknown')
}

/** The shell's agent banner: which agents need attention, stated once, or null when none do. */
export function useAgentBanner(): ComputedRef<AgentBannerState | null> {
  const { t } = useI18n()
  const { offlineAgents, offlineAgentCount, degradedAgents, degradedAgentCount } = useOfflineAgents()
  const { isAdmin } = useSession()

  function bannerMessage(severity: BannerSeverity, single: boolean): string {
    if (severity === 'offline') {
      return single ? t('shell.banner.agentSingleOffline') : t('shell.banner.agentMultiOffline')
    }
    return single ? t('shell.banner.agentSingleDegraded') : t('shell.banner.agentMultiDegraded')
  }

  // bannerLink goes to the first agent's node when it is bound to one. An agent that never bound
  // (Docker unreachable from its first start) has no node page, so it goes to Settings > Agents, the
  // only surface that lists it with its last error. That section is admin-only, so a viewer gets no
  // link: the banner already says what is wrong, and no page a viewer can open says more.
  function bannerLink(first: Agent): Pick<AgentBannerState, 'to' | 'linkLabel'> {
    if (first.nodeId) return { to: `/nodes/${first.nodeId}`, linkLabel: t('shell.banner.viewNode') }
    if (!isAdmin.value) return { to: null, linkLabel: '' }
    return { to: '/settings?section=agents', linkLabel: t('shell.banner.viewAgent') }
  }

  // bannerFor states one group of agents that need attention, or nothing when the group is empty.
  function bannerFor(agents: Agent[], count: number, severity: BannerSeverity): AgentBannerState | null {
    const [first] = agents
    if (!first) return null

    const single = count === 1

    return {
      kind: single ? 'single' : 'multiple',
      severity,
      nodeName: bannerSubject(first, count, severity),
      message: bannerMessage(severity, single),
      lastContact: bannerLastContact(first, severity),
      lastError: severity === 'degraded' && single ? (first.lastError ?? null) : null,
      ...bannerLink(first),
    }
  }

  return computed(() => {
    // Offline wins when both are present: an offline agent has no transport at all, and every fact
    // it reported is frozen.
    const offline = bannerFor(offlineAgents.value, offlineAgentCount.value, 'offline')
    if (offline) return offline

    // Degraded is its own banner rather than a flavour of offline: the agent is connected but cannot
    // reach its local Docker daemon, so its inventory has stopped moving and node-local actions are
    // blocked (docs/features/ui/nodes.md#agent-status). It was silently removed once; the tests
    // guard it.
    return bannerFor(degradedAgents.value, degradedAgentCount.value, 'degraded')
  })
}
