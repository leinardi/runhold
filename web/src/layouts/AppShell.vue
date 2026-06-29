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
import { useConnectionState } from '@/composables/useConnectionState'
import { useOfflineAgents } from '@/composables/useOfflineAgents'
import CommandPalette from '@/components/CommandPalette.vue'
import ShortcutOverlay from '@/components/ShortcutOverlay.vue'
import ErrorBanner from '@/components/ErrorBanner.vue'
import ConnectionLostBanner from '@/components/ConnectionLostBanner.vue'
import { formatRelative } from '@/composables/useTimeFormat'

const { t } = useI18n()
const { collapsed, mobileOpen, closeMobile } = useSidebar()
const { isConnected } = useConnectionState()
const { offlineAgents, offlineAgentCount, degradedAgents, degradedAgentCount } = useOfflineAgents()

// fallow-ignore-next-line complexity
const agentBanner = computed(() => {
  // Degraded agents (docker daemon unreachable) take priority over offline agents.
  const degraded = degradedAgents.value
  const offline = offlineAgents.value

  if (degraded.length > 0) {
    const [first] = degraded
    const nodeName = first.displayName || first.hostname
    if (degradedAgentCount.value === 1) {
      return {
        kind: 'single' as const,
        severity: 'degraded' as const,
        nodeId: first.nodeId ?? first.agentId,
        nodeName,
        message: t('shell.banner.agentSingleDegraded'),
        lastContact: first.lastSeenAt ? formatRelative(first.lastSeenAt) : null,
        lastError: first.lastError ?? null,
      }
    }
    return {
      kind: 'multiple' as const,
      severity: 'degraded' as const,
      nodeId: first.nodeId ?? first.agentId,
      nodeName: `${degradedAgentCount.value}`,
      message: t('shell.banner.agentMultiDegraded'),
      lastContact: null,
    }
  }

  if (offline.length > 0) {
    const [first] = offline
    const nodeName = first.displayName || first.hostname
    if (offlineAgentCount.value === 1) {
      return {
        kind: 'single' as const,
        severity: 'offline' as const,
        nodeId: first.nodeId ?? first.agentId,
        nodeName,
        message: t('shell.banner.agentSingleOffline'),
        lastContact: first.lastSeenAt ? formatRelative(first.lastSeenAt) : 'unknown',
      }
    }
    return {
      kind: 'multiple' as const,
      severity: 'offline' as const,
      nodeId: first.nodeId ?? first.agentId,
      nodeName: `${offlineAgentCount.value} agents`,
      message: t('shell.banner.agentMultiOffline'),
      lastContact: first.lastSeenAt ? formatRelative(first.lastSeenAt) : 'unknown',
    }
  }

  return null
})

useKeyboardNav()
useEventStream()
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
      <ConnectionLostBanner />
      <Topbar />

      <Transition name="banner">
        <div
          v-if="agentBanner"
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
              v-if="agentBanner.lastContact"
              class="agent-banner__faint"
            > {{ t('shell.banner.lastContact', { time: agentBanner.lastContact }) }}</span>
            <span
              v-if="'lastError' in agentBanner && agentBanner.lastError"
              class="agent-banner__faint agent-banner__last-error"
            > — {{ agentBanner.lastError }}</span>
          </span>
          <RouterLink
            :to="`/nodes/${agentBanner.nodeId}`"
            class="agent-banner__link"
          >
            {{ t('shell.banner.viewNode') }}
            <ArrowRight
              :size="14"
              :stroke-width="1.75"
              aria-hidden="true"
            />
          </RouterLink>
        </div>
      </Transition>

      <Transition name="banner">
        <ErrorBanner
          v-if="!isConnected"
          :message="t('shell.banner.connectionLost')"
          :detail="t('shell.banner.connectionLostDetail')"
        />
      </Transition>

      <main
        role="main"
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
