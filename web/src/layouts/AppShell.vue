<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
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

const { collapsed, mobileOpen, closeMobile } = useSidebar()
const { isConnected } = useConnectionState()
const { offlineAgents, offlineAgentCount } = useOfflineAgents()

// fallow-ignore-next-line complexity
function formatRelative(dateStr: string | null | undefined): string {
  if (!dateStr) return 'unknown'
  const diff = Date.now() - new Date(dateStr).getTime()
  const mins = Math.floor(diff / 60_000)
  const hours = Math.floor(diff / 3_600_000)
  const days = Math.floor(diff / 86_400_000)
  if (mins < 60) return `${mins}m ago`
  if (hours < 24) return `${hours}h ago`
  return `${days}d ago`
}

// fallow-ignore-next-line complexity
const offlineAgentBanner = computed(() => {
  const [first] = offlineAgents.value
  if (!first) return null
  const nodeName = first.displayName || first.hostname
  if (offlineAgentCount.value === 1) {
    return {
      kind: 'single' as const,
      nodeId: first.nodeId ?? first.agentId,
      nodeName,
      message: 'is offline. Some actions are unavailable.',
      lastContact: formatRelative(first.lastSeenAt),
    }
  }
  return {
    kind: 'multiple' as const,
    nodeId: first.nodeId ?? first.agentId,
    nodeName: `${offlineAgentCount.value} agents`,
    message: 'are offline. Some actions are unavailable.',
    lastContact: formatRelative(first.lastSeenAt),
  }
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
      <Topbar />

      <Transition name="banner">
        <div
          v-if="offlineAgentBanner"
          class="agent-banner"
          role="alert"
        >
          <TriangleAlert
            :size="16"
            :stroke-width="1.75"
            aria-hidden="true"
            class="agent-banner__icon"
          />
          <span class="agent-banner__message">
            <template v-if="offlineAgentBanner.kind === 'single'">
              Agent on <span class="agent-banner__node">{{ offlineAgentBanner.nodeName }}</span> {{ offlineAgentBanner.message }}
            </template>
            <template v-else>
              <span class="agent-banner__node">{{ offlineAgentBanner.nodeName }}</span> {{ offlineAgentBanner.message }}
            </template>
            <span class="agent-banner__faint"> Last contact: {{ offlineAgentBanner.lastContact }}.</span>
          </span>
          <RouterLink
            :to="`/nodes/${offlineAgentBanner.nodeId}`"
            class="agent-banner__link"
          >
            View node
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
          message="Lost connection to the controller. Reconnecting…"
          detail="cached data shown · mutating actions disabled"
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
