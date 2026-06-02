<script setup lang="ts">
import Sidebar from './Sidebar.vue'
import Topbar from './Topbar.vue'
import { useSidebar } from '@/composables/useSidebar'
import { useKeyboardNav } from '@/composables/useKeyboardNav'
import { useEventStream } from '@/composables/useEventStream'
import { useConnectionState } from '@/composables/useConnectionState'
import ToastStack from '@/components/ToastStack.vue'
import CommandPalette from '@/components/CommandPalette.vue'
import ShortcutOverlay from '@/components/ShortcutOverlay.vue'

const { mobileOpen, closeMobile } = useSidebar()
const { isConnected, isReconnecting } = useConnectionState()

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
          v-if="!isConnected"
          class="shell__banner"
          role="alert"
          aria-live="assertive"
        >
          <span v-if="isReconnecting">Reconnecting to server…</span>
          <span v-else>Connection lost. Waiting to reconnect…</span>
        </div>
      </Transition>

      <main
        role="main"
        class="shell__content"
      >
        <slot />
      </main>
    </div>
  </div>

  <ToastStack />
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
  background: oklch(0 0 0 / 0.55);
  z-index: 40;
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

.shell__banner {
  background: var(--warn-bg);
  border-bottom: 1px solid var(--warn-border);
  color: var(--warn);
  font-size: var(--text-sm);
  font-weight: 500;
  padding: 8px var(--space-6);
  text-align: center;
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
