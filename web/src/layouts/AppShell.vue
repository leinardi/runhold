<!--
  - This file is part of Runhold.
  -
  - Copyright (c) 2026 Roberto Leinardi
  -
  - Runhold is free software: you can redistribute it and/or modify
  - it under the terms of the GNU General Public License as published by
  - the Free Software Foundation, either version 3 of the License, or
  - (at your option) any later version.
  -
  - Runhold is distributed in the hope that it will be useful,
  - but WITHOUT ANY WARRANTY; without even the implied warranty of
  - MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
  - GNU General Public License for more details.
  -
  - You should have received a copy of the GNU General Public License
  - along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
  -->

<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ArrowRight, TriangleAlert } from '@lucide/vue'
import Sidebar from './Sidebar.vue'
import Topbar from './Topbar.vue'
import { useSidebar } from '@/composables/useSidebar'
import { useKeyboardNav } from '@/composables/useKeyboardNav'
import { useEventStream } from '@/composables/useEventStream'
import { useControllerProbe } from '@/composables/useControllerProbe'
import { useConnectionState } from '@/composables/useConnectionState'
import { useOfflineAgents } from '@/composables/useOfflineAgents'
import CommandPalette from '@/components/CommandPalette.vue'
import ShortcutOverlay from '@/components/ShortcutOverlay.vue'
import ErrorBanner from '@/components/ErrorBanner.vue'
import RetryCountdown from '@/components/RetryCountdown.vue'
import { formatRelative } from '@/composables/useTimeFormat'
import type { Agent } from '@/api/agents'

const { t } = useI18n()
const { collapsed, mobileOpen, closeMobile } = useSidebar()
const { isUnreachable, streamDegraded, isReconnecting, retryAt, retryAttempt } = useConnectionState()
const { offlineAgents, offlineAgentCount, degradedAgents, degradedAgentCount } = useOfflineAgents()

type BannerSeverity = 'offline' | 'degraded'

interface AgentBanner {
  kind: 'single' | 'multiple'
  severity: BannerSeverity
  nodeName: string
  message: string
  lastContact: string | null
  lastError: string | null
  to: string
  linkLabel: string
}

function bannerMessage(severity: BannerSeverity, single: boolean): string {
  if (severity === 'offline') {
    return single ? t('shell.banner.agentSingleOffline') : t('shell.banner.agentMultiOffline')
  }
  return single ? t('shell.banner.agentSingleDegraded') : t('shell.banner.agentMultiDegraded')
}

// bannerSubject is who the banner names: the one agent, or how many. Offline's plural copy ("are
// offline") needs the noun; degraded's ("agents cannot reach…") already carries it.
function bannerSubject(first: Agent, count: number, severity: BannerSeverity): string {
  if (count === 1) return first.displayName || first.hostname
  return severity === 'offline' ? `${count} agents` : `${count}`
}

// bannerLastContact is only stated for offline agents. A degraded agent is still heartbeating, so a
// "last contact" beside "cannot reach its Docker daemon" would read as a contradiction.
function bannerLastContact(first: Agent, severity: BannerSeverity): string | null {
  if (severity !== 'offline') return null
  return first.lastSeenAt ? formatRelative(first.lastSeenAt) : 'unknown'
}

// bannerLink goes to the first agent's node when it is bound to one. An agent that never bound
// (Docker unreachable from its first start) has no node page, so it goes to Settings > Agents, the
// only surface that lists it with its last error.
function bannerLink(first: Agent): Pick<AgentBanner, 'to' | 'linkLabel'> {
  if (first.nodeId) return { to: `/nodes/${first.nodeId}`, linkLabel: t('shell.banner.viewNode') }
  return { to: '/settings?section=agents', linkLabel: t('shell.banner.viewAgent') }
}

// bannerFor states one group of agents that need attention, or nothing when the group is empty.
function bannerFor(agents: Agent[], count: number, severity: BannerSeverity): AgentBanner | null {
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

const agentBanner = computed(() => {
  // Offline wins when both are present: an offline agent has no transport at all, and every fact it
  // reported is frozen.
  const offline = bannerFor(offlineAgents.value, offlineAgentCount.value, 'offline')
  if (offline) return offline

  // Degraded is its own banner rather than a flavour of offline: the agent is connected but cannot
  // reach its local Docker daemon, so its inventory has stopped moving and node-local actions are
  // blocked (docs/features/ui/nodes.md#agent-status). It was silently removed once; the tests guard it.
  return bannerFor(degradedAgents.value, degradedAgentCount.value, 'degraded')
})

useKeyboardNav()
useEventStream()
// REST is authoritative for reachability, so the console asks the controller directly rather than
// inferring it from a WebSocket that answers a different question.
useControllerProbe()
</script>

<template>
  <div
    class="shell"
    :class="{ 'shell--sidebar-collapsed': collapsed }"
  >
    <!-- Mobile scrim -->
    <Transition name="scrim">
      <div
        v-if="mobileOpen"
        class="shell__scrim"
        aria-hidden="true"
        @click="closeMobile"
      />
    </Transition>

    <Sidebar :class="{ 'sidebar--mobile-open': mobileOpen }" />

    <div class="shell__body">
      <Topbar />

      <!-- Two banners, two facts. The controller being unreachable stops everything and is stated
           in danger tokens; a paused stream only means the page will not update itself, which is a
           warning, and saying "connection lost" there would send an operator looking for an outage
           that is not happening. This is the only connection-lost banner, directly under the top bar
           as in the console kit. -->
      <Transition name="banner">
        <ErrorBanner
          v-if="isUnreachable"
          :message="t('shell.banner.connectionLost')"
          :detail="t('shell.banner.connectionLostDetail')"
        >
          <RetryCountdown
            v-if="isReconnecting && retryAt !== null"
            :retry-at="retryAt"
            :attempt="retryAttempt"
          />
        </ErrorBanner>
        <ErrorBanner
          v-else-if="streamDegraded"
          variant="warn"
          :message="t('connection.degraded')"
        />
      </Transition>

      <!-- Agent state is the controller's report; while the controller is unreachable that report is
           frozen, and the connection-lost banner above already says why actions are unavailable. -->
      <Transition name="banner">
        <div
          v-if="agentBanner && !isUnreachable"
          class="agent-banner"
          :class="`agent-banner--${agentBanner.severity}`"
          role="alert"
        >
          <TriangleAlert
            :size="16"
            :stroke-width="1.75"
            aria-hidden="true"
            class="agent-banner__icon"
          />
          <span class="agent-banner__message">
            <template v-if="agentBanner.kind === 'single'">
              {{ t('shell.banner.agentOnNode') }} <span class="agent-banner__node">{{ agentBanner.nodeName }}</span> {{ agentBanner.message }}
            </template>
            <template v-else>
              <span class="agent-banner__node">{{ agentBanner.nodeName }}</span> {{ agentBanner.message }}
            </template>
            <span
              v-if="agentBanner.lastError"
              class="agent-banner__faint agent-banner__last-error"
              :title="agentBanner.lastError"
            > — {{ agentBanner.lastError }}</span>
            <span
              v-if="agentBanner.lastContact"
              class="agent-banner__faint"
            >{{ ` ${t('shell.banner.lastContact', { time: agentBanner.lastContact })}` }}</span>
          </span>
          <RouterLink
            :to="agentBanner.to"
            class="agent-banner__link"
          >
            {{ agentBanner.linkLabel }}
            <ArrowRight
              :size="14"
              :stroke-width="1.75"
              aria-hidden="true"
            />
          </RouterLink>
        </div>
      </Transition>

      <main
        class="shell__content"
      >
        <slot />
      </main>
    </div>
  </div>

  <CommandPalette />
  <ShortcutOverlay />
</template>

<style scoped>
.shell {
  display: grid;
  grid-template-columns: 236px 1fr;
  min-height: 100dvh;
  background: var(--bg-void);
  transition: grid-template-columns var(--dur-base) var(--ease-out);
}

.shell--sidebar-collapsed {
  grid-template-columns: 60px 1fr;
}

.shell__body {
  display: flex;
  flex-direction: column;
  min-width: 0;
  background: var(--bg-base);
}

.shell__content {
  flex: 1;
  padding: var(--space-6);
  min-width: 0;
}

.shell__scrim {
  position: fixed;
  inset: 0;
  background: var(--scrim);
  z-index: 40;
}

.agent-banner {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  padding: var(--space-2-5) var(--space-6);
  background: var(--warn-bg);
  border-bottom: 1px solid var(--warn-border);
  color: var(--warn-fg);
  font-size: var(--text-sm);
}

.agent-banner__icon {
  flex: none;
}

.agent-banner__message {
  flex: 1;
}

.agent-banner__node {
  color: var(--fg);
  font-family: var(--font-mono);
  font-weight: var(--weight-semibold);
}

.agent-banner__faint {
  color: var(--fg-faint);
}

.agent-banner__last-error {
  display: inline-block;
  max-width: 40ch;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  vertical-align: bottom;
}

.agent-banner__link {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  flex: none;
  padding: var(--space-1) var(--space-2-5);
  border: 1px solid var(--warn-border);
  border-radius: var(--radius-md);
  background: transparent;
  color: var(--warn-fg);
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
  text-decoration: none;
  white-space: nowrap;
}

.agent-banner__link:hover {
  background: var(--warn-bg);
}

.agent-banner__link:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 0;
}

/* Tablet: icon rail */
@media (max-width: 1024px) {
  .shell {
    grid-template-columns: 60px 1fr;
  }
}

/* Mobile: off-canvas sidebar */
@media (max-width: 768px) {
  .shell {
    grid-template-columns: 1fr;
  }

  .shell__content {
    padding: var(--space-4) 13px;
  }

  .agent-banner {
    flex-wrap: wrap;
    padding-left: var(--space-3-5);
    padding-right: var(--space-3-5);
  }
}

.scrim-enter-active,
.scrim-leave-active {
  transition: opacity var(--dur-base) var(--ease-out);
}

.scrim-enter-from,
.scrim-leave-to {
  opacity: 0;
}

.banner-enter-active,
.banner-leave-active {
  transition:
    opacity var(--dur-base) var(--ease-out),
    max-height var(--dur-base) var(--ease-out);
  overflow: hidden;
  max-height: 48px;
}

.banner-enter-from,
.banner-leave-to {
  opacity: 0;
  max-height: 0;
}
</style>
