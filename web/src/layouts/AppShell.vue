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
import { ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Sidebar from './Sidebar.vue'
import Topbar from './Topbar.vue'
import AgentBanner from './AgentBanner.vue'
import { useSidebar } from '@/composables/useSidebar'
import { useKeyboardNav } from '@/composables/useKeyboardNav'
import { suspendEventStream, useEventStream } from '@/composables/useEventStream'
import { useControllerProbe } from '@/composables/useControllerProbe'
import { useConnectionState } from '@/composables/useConnectionState'
import { useAgentBanner } from '@/composables/useAgentBanner'
import { useCommandPalette } from '@/composables/useCommandPalette'
import { forgetUser, useSessionRecovery } from '@/composables/useSession'
import AuthRequiredState from '@/components/AuthRequiredState.vue'
import CommandPalette from '@/components/CommandPalette.vue'
import ShortcutOverlay from '@/components/ShortcutOverlay.vue'
import ErrorBanner from '@/components/ErrorBanner.vue'
import RetryCountdown from '@/components/RetryCountdown.vue'
import RuntimePanelHost from '@/components/runtime/RuntimePanelHost.vue'
import {
  closeRuntimePanel,
  isRuntimePanelOpen,
  registerRuntimePanelFallback,
} from '@/composables/useRuntimePanel'

const { t } = useI18n()
const { collapsed, mobileOpen, closeMobile } = useSidebar()
const {
  isUnreachable,
  isAuthRequired,
  streamDegraded,
  isReconnecting,
  retryAt,
  retryAttempt,
} = useConnectionState()
const { close: closePalette } = useCommandPalette()

const agentBanner = useAgentBanner()

// The page's main region, and the box it shares with the runtime panel docked below it.
const mainEl = ref<HTMLElement | null>(null)
const workspaceEl = ref<HTMLElement | null>(null)

// Where focus goes when the panel closes and the control that opened it is gone.
registerRuntimePanelFallback(() => mainEl.value)

// The panel belongs to the page that opened it: its target is that page's object, so navigating
// away closes it rather than leaving it docked under a page about something else.
const route = useRoute()
watch(() => route.path, () => closeRuntimePanel())

// Losing the sign-in tears down everything that runs as the old identity, before the auth state
// renders and whichever request noticed: an ordinary 401, the probe's, the stream ticket's, a
// proxy's login redirect. The page goes with the slot; the panel, the palette and the stream live
// outside it, so they are closed here, and the identity is forgotten so the account chip names
// nobody. Nothing reopens on recovery — the operator opens them again, as whoever they now are.
watch(isAuthRequired, (required) => {
  if (!required) return

  forgetUser()
  closeRuntimePanel()
  closePalette()
  suspendEventStream()
}, { flush: 'sync', immediate: true })

useKeyboardNav()
useSessionRecovery()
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

    <div
      class="shell__body"
      :class="{ 'shell__body--ws': isRuntimePanelOpen }"
    >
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
        <AgentBanner
          v-if="agentBanner && !isUnreachable"
          :banner="agentBanner"
        />
      </Transition>

      <!-- The workspace: the page and the runtime panel docked below it. With the panel open the
           shell stops growing past the viewport, the top bar and banners stay put, and the page
           scrolls inside its own region above the panel — push, not overlay. -->
      <div
        ref="workspaceEl"
        class="shell__workspace"
      >
        <main
          ref="mainEl"
          class="shell__content"
          tabindex="-1"
        >
          <AuthRequiredState v-if="isAuthRequired" />
          <slot v-else />
        </main>
        <RuntimePanelHost :workspace="workspaceEl" />
      </div>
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

.shell__workspace {
  display: flex;
  flex: 1 0 auto;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
}

.shell__content {
  flex: 1;
  padding: var(--space-6);
  min-width: 0;
}

/* Focus lands here only programmatically — the fallback when the panel closes and the control that
   opened it is gone. The region is not a control, so it draws no ring. */
.shell__content:focus {
  outline: none;
}

.shell__body--ws {
  height: 100dvh;
  overflow: hidden;
}

.shell__body--ws .shell__workspace {
  flex: 1 1 0;
  overflow: hidden;
}

.shell__body--ws .shell__content {
  flex: 1 1 0;
  min-height: 0;
  overflow: auto;
}

.shell__scrim {
  position: fixed;
  inset: 0;
  background: var(--scrim);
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

  /* The detail band's negative margins are the same token, so the band meets both edges. */
  .shell__content {
    padding: var(--space-4) var(--space-3-5);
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
