<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import { TriangleAlert } from '@lucide/vue'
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

const { mobileOpen, closeMobile } = useSidebar()
const { isConnected } = useConnectionState()
const { offlineAgents, offlineAgentCount } = useOfflineAgents()

const offlineAgentLabel = computed(() => {
  const [first] = offlineAgents.value
  if (offlineAgentCount.value === 1 && first) {
    return `Agent ${first.displayName || first.hostname} is offline. Data may be stale.`
  }
  return `${offlineAgentCount.value} agents are offline. Data may be stale.`
})

useKeyboardNav()
useEventStream()
</script>

<template>
  <div class="shell">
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
          v-if="offlineAgentCount > 0"
          class="agent-banner"
          role="alert"
        >
          <TriangleAlert
            :size="16"
            :stroke-width="1.75"
            aria-hidden="true"
          />
          <span>{{ offlineAgentLabel }}</span>
          <RouterLink
            to="/nodes"
            class="agent-banner__link"
          >
            View node →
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
  gap: var(--space-2);
  padding: var(--space-2) var(--space-4-5);
  background: var(--warn-bg);
  border-bottom: 1px solid var(--warn-border);
  color: var(--fg);
  font-size: var(--text-sm);
}

.agent-banner__link {
  margin-left: auto;
  color: var(--primary);
  font-weight: var(--weight-medium);
  text-decoration: none;
  white-space: nowrap;
}

.agent-banner__link:hover {
  color: var(--primary-hover);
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
