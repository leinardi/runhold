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
import { computed, ref, watch } from 'vue'
import { useIntervalFn, useEventListener } from '@vueuse/core'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useQueryClient } from '@tanstack/vue-query'
import { ChevronDown, Menu, Monitor, Moon, RefreshCw, Search, Sun } from '@lucide/vue'
import { MOBILE_NAV_ID, useSidebar } from '@/composables/useSidebar'
import { useCommandPalette } from '@/composables/useCommandPalette'
import { useConnectionState } from '@/composables/useConnectionState'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import ControllerStatusPopover from '@/components/ControllerStatusPopover.vue'
import AccountMenu from '@/components/AccountMenu.vue'
import { refreshControllerStatus } from '@/composables/useControllerProbe'
import { useTheme, type Theme } from '@/composables/useTheme'
import { useToast } from '@/composables/useToast'
import { isRuntimePanelOpen } from '@/composables/useRuntimePanel'
import { commandPaletteShortcutLabel } from '@/lib/shortcuts'

const { t } = useI18n()

const THEME_META: Record<Theme, { icon: typeof Monitor }> = {
  system: { icon: Monitor },
  light: { icon: Sun },
  dark: { icon: Moon },
}

const route = useRoute()
const queryClient = useQueryClient()
const toast = useToast()
const { mobileOpen, toggleMobile } = useSidebar()
const { open: openPalette } = useCommandPalette()
const { connectionState, isUnreachable } = useConnectionState()
const { theme, setTheme } = useTheme()

const refreshing = ref(false)
const lastRefresh = ref(Date.now())
const clock = ref(Date.now())

const { pause: pauseClock, resume: resumeClock } = useIntervalFn(() => {
  clock.value = Date.now()
}, 20_000)

useEventListener(document, 'visibilitychange', () => {
  if (document.hidden) {
    pauseClock()
  } else {
    clock.value = Date.now()
    resumeClock()
  }
})

// One freshness answer for the refresh tooltip and the popover's Cached data line, never two.
const freshness = computed(() => {
  const s = Math.max(0, Math.round((clock.value - lastRefresh.value) / 1000))
  if (s < 45) return t('connection.freshness.justNow')

  const m = Math.round(s / 60)
  if (m < 60) return t('connection.freshness.minutes', { n: m })

  return t('connection.freshness.hours', { n: Math.round(m / 60) })
})

const statusOpen = ref(false)

// Opening the popover is asking "what is the state now": answer from a fresh probe rather than
// whatever the last scheduled one saw, which can be a minute old.
watch(statusOpen, (open) => {
  if (open) refreshControllerStatus()
})

const healthLabel = computed(() => {
  if (isUnreachable.value) return t('shell.topbar.controllerUnreachable')
  if (connectionState.value === 'unauthenticated') return t('shell.topbar.authRequired')
  if (connectionState.value === 'degraded') return t('shell.topbar.degraded')
  return t('shell.topbar.connected')
})

const showRefresh = computed(() => !route.path.startsWith('/settings') && !isRuntimePanelOpen.value)

const refreshTitle = computed(() => {
  if (isUnreachable.value) return t('shell.topbar.controllerUnreachableTitle')
  if (refreshing.value) return t('shell.topbar.refreshing')
  return t('shell.topbar.refreshTitle', { freshness: freshness.value })
})

const refreshAriaLabel = computed(() => {
  if (refreshing.value) return t('shell.topbar.refreshingAriaLabel')
  return t('shell.topbar.refreshAriaLabel', { freshness: freshness.value })
})

async function refreshData() {
  // Only unreachability disables a refresh (D7): a paused stream is exactly when an operator wants
  // to fetch by hand, and disabling the button there removes the one control that still works.
  if (isUnreachable.value || refreshing.value) return
  refreshing.value = true
  try {
    refreshControllerStatus()
    await queryClient.invalidateQueries()
    lastRefresh.value = Date.now()
    clock.value = lastRefresh.value
    toast.success(t('toast.data.refreshed'), { description: t('toast.data.inSync') })
  } finally {
    refreshing.value = false
  }
}

const themeMeta = computed(() => THEME_META[theme.value])
const themeName = computed(() => theme.value === 'light' ? t('shell.topbar.theme.light')
  : theme.value === 'dark' ? t('shell.topbar.theme.dark')
  : t('shell.topbar.theme.system'))

function cycleTheme() {
  const nextTheme: Theme = theme.value === 'system' ? 'light' : theme.value === 'light' ? 'dark' : 'system'
  setTheme(nextTheme)
}
</script>

<template>
  <header
    class="topbar"
  >
    <button
      class="topbar__hamburger"
      :aria-label="mobileOpen ? t('shell.topbar.closeNav') : t('shell.topbar.openNav')"
      :aria-expanded="mobileOpen"
      :aria-controls="MOBILE_NAV_ID"
      @click="toggleMobile"
    >
      <Menu
        :size="20"
        :stroke-width="1.75"
      />
    </button>

    <!-- The dot states the verdict; the popover states the facts behind it. It is a dialog rather
         than a tooltip because it is read, not glanced at: several sections, and a retry countdown
         that changes while it is open. -->
    <Popover v-model:open="statusOpen">
      <PopoverTrigger as-child>
        <button
          class="topbar__health"
          :class="{
            'topbar__health--bad': isUnreachable,
            'topbar__health--degraded': connectionState === 'degraded' || connectionState === 'unauthenticated',
          }"
          type="button"
          aria-haspopup="dialog"
          :aria-expanded="statusOpen"
          :aria-label="t('shell.topbar.statusAriaLabel', { state: healthLabel })"
          :title="t('shell.topbar.statusTitle')"
        >
          <span
            class="topbar__health-dot"
            :class="{ pulse: connectionState === 'connected' }"
            aria-hidden="true"
          />
          <span class="topbar__health-label">{{ healthLabel }}</span>
          <ChevronDown
            :size="13"
            :stroke-width="1.75"
            class="topbar__health-chevron"
            aria-hidden="true"
          />
        </button>
      </PopoverTrigger>
      <!-- The live region cannot live on the trigger: role="status" and role="button" are not the
           same element's job. Degradation caused by the controller rather than the stream has no
           banner, so without this it would change nothing a screen reader hears. -->
      <span
        class="sr-only"
        role="status"
        aria-live="polite"
      >{{ healthLabel }}</span>
      <PopoverContent
        class="topbar__status-pop"
        side="bottom"
        align="start"
        :aria-label="t('shell.topbar.statusDialogLabel')"
      >
        <ControllerStatusPopover :freshness="freshness" />
      </PopoverContent>
    </Popover>

    <div style="flex: 1" />

    <button
      class="topbar__search"
      :aria-label="t('shell.topbar.searchAriaLabel')"
      @click="openPalette"
    >
      <Search
        :size="15"
        :stroke-width="1.75"
        class="topbar__search-icon"
      />
      <span class="topbar__search-text">{{ t('shell.topbar.searchOrCommand') }}</span>
      <span class="topbar__kbd-group">
        <span class="topbar__kbd">/</span>
        <span class="topbar__kbd">{{ commandPaletteShortcutLabel }}</span>
      </span>
    </button>

    <div class="topbar__user">
      <!-- Operator-initiated re-sync. Hidden on Settings; disabled while offline. -->
      <button
        v-if="showRefresh"
        class="topbar__icon-btn topbar__refresh-btn"
        :disabled="isUnreachable || refreshing"
        :aria-busy="refreshing"
        :title="refreshTitle"
        :aria-label="refreshAriaLabel"
        @click="refreshData"
      >
        <RefreshCw
          :size="15"
          :stroke-width="1.75"
          :class="{ 'topbar__refresh-icon--spin': refreshing }"
          aria-hidden="true"
        />
      </button>

      <button
        class="topbar__icon-btn topbar__theme-toggle"
        :aria-label="t('shell.topbar.theme.ariaLabel', { label: themeName })"
        :title="t('shell.topbar.theme.label', { label: themeName })"
        @click="cycleTheme"
      >
        <component
          :is="themeMeta.icon"
          :size="16"
          :stroke-width="1.75"
          aria-hidden="true"
        />
      </button>
      <AccountMenu />
    </div>
  </header>
</template>

<style scoped>
.topbar {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  height: var(--topbar-h);
  padding: 0 var(--space-4-5);
  background: var(--surface-glass);
  border-bottom: 1px solid var(--border-subtle);
  backdrop-filter: blur(8px);
  position: sticky;
  top: 0;
  z-index: var(--z-sticky);
}

.topbar__hamburger {
  display: none;
  align-items: center;
  justify-content: center;
  border: none;
  background: transparent;
  color: var(--fg-muted);
  border-radius: var(--radius-md);
  cursor: pointer;
  flex-shrink: 0;
}

.topbar__hamburger:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.topbar__hamburger:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 0;
}

.topbar__health {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  height: 30px;
  padding: 0 var(--space-3);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-full);
  background: var(--surface-2);
  color: var(--fg-muted);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
  white-space: nowrap;
  flex-shrink: 0;
  cursor: pointer;
}

.topbar__health:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 0;
}

.topbar__health--bad {
  border-color: var(--danger-border);
  background: var(--danger-bg);
  color: var(--danger-fg);
}

/* The third state, on warn tokens: the controller answers, something behind it does not. Danger
   here would send an operator looking for an outage that is not happening. */
.topbar__health--degraded {
  border-color: var(--warn-border);
  background: var(--warn-bg);
  color: var(--warn-fg);
}

.topbar__health--degraded .topbar__health-dot {
  background: var(--warn);
  box-shadow: none;
}

.topbar__health--bad .topbar__health-dot {
  background: var(--danger);
  box-shadow: none;
}

.topbar__health-dot {
  width: 7px;
  height: 7px;
  border-radius: var(--radius-full);
  color: var(--ok);
  background: var(--ok);
  box-shadow: 0 0 0 3px var(--ok-bg);
  flex-shrink: 0;
}

.topbar__health-label {
  font-size: var(--text-sm);
}

.topbar__health-chevron {
  flex-shrink: 0;
  color: var(--fg-faint);
}

/* On the tinted states the faint grey reads as a smudge; the chevron takes the pill's own ink. */
.topbar__health--bad .topbar__health-chevron,
.topbar__health--degraded .topbar__health-chevron {
  color: inherit;
}

.topbar__search {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  flex: 0 1 360px;
  min-width: 240px;
  max-width: 420px;
  height: 34px;
  padding: 0 var(--space-3);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  background: var(--surface-2);
  cursor: pointer;
  color: var(--fg-subtle);
  line-height: normal;
  text-align: left;
  white-space: nowrap;
}

.topbar__search:hover {
  border-color: var(--border-default);
}

.topbar__search:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 0;
}

.topbar__search-icon {
  flex-shrink: 0;
}

.topbar__search-text {
  flex: 1;
  font-size: var(--text-sm);
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}

.topbar__kbd-group {
  display: flex;
  gap: var(--space-1);
  flex-shrink: 0;
}

.topbar__kbd {
  font-family: var(--font-mono);
  font-size: var(--text-micro);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-xs);
  padding: 1px var(--space-1-5);
  color: var(--fg-faint);
}

.topbar__user {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  flex-shrink: 0;
}

.topbar__icon-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  height: 34px;
  min-width: 34px;
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  background: var(--surface-2);
  color: var(--fg-muted);
  cursor: pointer;
  transition:
    background var(--dur-fast) var(--ease-out),
    color var(--dur-fast) var(--ease-out),
    border-color var(--dur-fast) var(--ease-out);
}

.topbar__icon-btn:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.topbar__icon-btn:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 0;
}

.topbar__icon-btn:disabled {
  opacity: 0.5;
  pointer-events: none;
}

.topbar__refresh-icon--spin {
  animation: topbar-spin 0.9s linear infinite;
}

@keyframes topbar-spin {
  to {
    transform: rotate(360deg);
  }
}

@media (max-width: 768px) {
  .topbar {
    gap: var(--space-2-5);
    padding: 0 var(--space-3);
  }

  .topbar__hamburger {
    display: flex;
  }

  /* Every control here is a 44px touch target (viewports.md), its label hidden or not. */
  .topbar__health,
  .topbar__hamburger,
  .topbar__icon-btn {
    min-width: 44px;
    min-height: 44px;
    justify-content: center;
  }

  .topbar__health-label {
    display: none;
  }

  /* Icon-only (viewports.md): the label and the shortcut hints would push refresh, theme and the
     account chip off a phone's screen. Still a 44px target. */
  .topbar__search {
    flex: 0 0 44px;
    min-width: 0;
    height: 44px;
    padding: 0;
    justify-content: center;
  }

  .topbar__search-text,
  .topbar__kbd-group {
    display: none;
  }
}
</style>
