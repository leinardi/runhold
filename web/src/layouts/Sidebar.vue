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
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  Boxes,
  CalendarClock,
  Container,
  History,
  LayoutDashboard,
  Network,
  Server,
  Settings,
} from '@lucide/vue'
import { useQuery } from '@tanstack/vue-query'
import { useSidebar } from '@/composables/useSidebar'
import { useProblems } from '@/composables/useProblems'
import { useMaintenanceAttention } from '@/composables/useMaintenanceAttention'
import { listWorkloads, workloadKeys } from '@/api/workloads'
import logomarkUrl from '@/assets/logomark.svg'

const { t } = useI18n()
const route = useRoute()
const { collapsed } = useSidebar()
const { problems, count: problemCount } = useProblems()
const { count: maintenanceCount, hasError: maintenanceHasError } = useMaintenanceAttention()

// The Workloads badge is the server's own count over the whole matching set, not a tally of a
// loaded page: the list is paginated, and counting what happens to be in hand is how a badge comes
// to disagree with the chip the operator sees on landing. One row is requested because the counts
// describe the set, not the page.
const { data: workloadCounts } = useQuery({
  queryKey: workloadKeys.list({ limit: 1 }),
  queryFn: ({ signal }) => listWorkloads({ limit: 1 }, signal),
  staleTime: 30_000,
})

// docs/features/ui/navigation.md, Attention-count badges: exception-first, never inventory. Only
// these three items carry one — Containers, Resources and Nodes are inventories, Activity is a log,
// Settings is configuration.
//
// Severity follows the same rule everywhere: warn by default, promoted to error when a counted item
// is itself at error severity.
//
// The Workloads count arrives as a bare number, but what it counts is not open to interpretation:
// the server's needsAttention chip is a failed status or an active rollback, and both are danger
// everywhere else in the console — StatusBadge renders them that way and the dashboard's own
// problems projection calls them danger. A warn badge here beside an error badge on Dashboard for
// the same failure would be the console disagreeing with itself.
const attention = computed<Record<string, { count: number; error: boolean } | undefined>>(() => {
  const needsAttention = workloadCounts.value?.counts.needsAttention ?? 0

  return {
  dashboard: {
    count: problemCount.value,
    error: problems.value.some((problem) => problem.severity === 'danger'),
  },
  workloads: {
    count: needsAttention,
    error: needsAttention > 0,
  },
  maintenance: {
    count: maintenanceCount.value,
    error: maintenanceHasError.value,
  },
  }
})

function badgeFor(routeName: string): { count: number; error: boolean } | null {
  const badge = attention.value[routeName]
  // Never a zero badge: the badge exists to say something is wrong, and a 0 says nothing.
  if (!badge || badge.count === 0) return null

  return badge
}

// The count belongs in the accessible name, or a screen reader reads the badge as a bare number
// next to the destination and the operator has to guess what it counts.
function linkLabel(item: { name: string; routeName: string }): string | undefined {
  const badge = badgeFor(item.routeName)
  if (!badge) return undefined

  // Pluralized: a screen reader reading "Workloads, 1 items need attention" is the kind of detail
  // that makes assistive output sound like a machine reading a template.
  return t(
    'shell.sidebar.attentionAria',
    { name: item.name, count: badge.count },
    badge.count,
  )
}

const navItems = computed(() => [
  { name: t('shell.sidebar.nav.dashboard'), to: '/', routeName: 'dashboard', icon: LayoutDashboard },
  { name: t('shell.sidebar.nav.workloads'), to: '/workloads', routeName: 'workloads', icon: Boxes },
  { name: t('shell.sidebar.nav.containers'), to: '/containers', routeName: 'containers', icon: Container },
  { name: t('shell.sidebar.nav.resources'), to: '/resources/networks', routeName: 'resources', icon: Network },
  { name: t('shell.sidebar.nav.nodes'), to: '/nodes', routeName: 'nodes', icon: Server },
  { name: t('shell.sidebar.nav.maintenance'), to: '/maintenance', routeName: 'maintenance', icon: CalendarClock },
  { name: t('shell.sidebar.nav.activity'), to: '/activity', routeName: 'activity', icon: History },
  { name: t('shell.sidebar.nav.settings'), to: '/settings', routeName: 'settings', icon: Settings },
])

const ROUTE_PARENT: Record<string, string> = {
  'workload-detail': 'workloads',
  'container-detail': 'containers',
  'node-detail': 'nodes',
}

function isActive(routeName: string): boolean {
  const name = String(route.name ?? '')
  return name === routeName || ROUTE_PARENT[name] === routeName
}

const sidebarClass = computed(() => ({
  'sidebar--collapsed': collapsed.value,
}))

const isDemoMode = import.meta.env.VITE_DEMO === '1'
</script>

<template>
  <aside
    class="sidebar"
    :class="sidebarClass"
    :aria-label="t('shell.sidebar.mainLabel')"
  >
    <div
      class="sidebar__logo"
      aria-hidden="true"
    >
      <img
        :src="logomarkUrl"
        alt=""
        class="sidebar__logomark"
        width="26"
        height="26"
      >
      <span class="sidebar__wordmark">
        <!-- eslint-disable-next-line @intlify/vue-i18n/no-raw-text -->
        <span class="sidebar__logo-run">Run</span><span class="sidebar__logo-hold">hold</span>
      </span>
    </div>

    <nav
      role="navigation"
      :aria-label="t('shell.sidebar.mainNav')"
    >
      <ul
        class="sidebar__nav"
      >
        <li
          v-for="item in navItems"
          :key="item.routeName"
        >
          <RouterLink
            :to="item.to"
            class="sidebar__link"
            :class="{ 'sidebar__link--active': isActive(item.routeName) }"
            :aria-current="isActive(item.routeName) ? 'page' : undefined"
            :aria-label="linkLabel(item)"
          >
            <component
              :is="item.icon"
              class="sidebar__icon"
              :size="17"
              :stroke-width="1.75"
            />
            <span class="sidebar__label">{{ item.name }}</span>
            <span
              v-if="badgeFor(item.routeName)"
              class="sidebar__count"
              :class="{ 'sidebar__count--error': badgeFor(item.routeName)!.error }"
              :title="t(
                'shell.sidebar.attentionTitle',
                { count: badgeFor(item.routeName)!.count },
                badgeFor(item.routeName)!.count,
              )"
              aria-hidden="true"
            >{{ badgeFor(item.routeName)!.count }}</span>
          </RouterLink>
        </li>
      </ul>
    </nav>

    <div class="spacer" />

    <div
      v-if="isDemoMode"
      class="sidebar__demo"
      :aria-label="t('shell.sidebar.demoMode')"
    >
      <span class="sidebar__demo-text">{{ t('shell.sidebar.demoMode') }}</span>
    </div>

    <div
      class="sidebar__hint"
      aria-hidden="true"
    >
      <i18n-t
        keypath="shell.sidebar.shortcutsHint"
        tag="span"
        class="sidebar__hint-text"
        scope="global"
      >
        <template #key>
          <kbd>?</kbd>
        </template>
        <template #nav>
          <kbd>g</kbd>
        </template>
      </i18n-t>
    </div>
  </aside>
</template>

<style scoped>
.sidebar {
  width: 236px;
  min-height: 100dvh;
  background: var(--surface-1);
  border-right: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  padding: var(--space-3-5) var(--space-3);
  gap: var(--space-0-5);
  position: sticky;
  top: 0;
  height: 100dvh;
  overflow-y: auto;
  overflow-x: hidden;
  transition: width var(--dur-base) var(--ease-out);
  flex-shrink: 0;
}

.sidebar--collapsed {
  width: 60px;
}

.sidebar__logo {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  padding: var(--space-1-5) var(--space-2) var(--space-4);
  white-space: nowrap;
  overflow: hidden;
}

.sidebar__logomark {
  width: 26px;
  height: 26px;
  flex-shrink: 0;
}

.sidebar__wordmark {
  font-family: var(--font-sans);
  font-size: var(--text-lg);
  font-weight: var(--weight-semibold);
  letter-spacing: var(--tracking-tight);
}

.sidebar--collapsed .sidebar__logo {
  opacity: 0;
  pointer-events: none;
}

.sidebar__logo-run {
  color: var(--fg);
}

.sidebar__logo-hold {
  color: var(--primary);
  font-weight: var(--weight-semibold);
}

.sidebar__nav {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: var(--space-0-5);
}

.sidebar__link {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  height: 36px;
  padding: 0 var(--space-2-5);
  border-radius: var(--radius-md);
  margin: 0;
  color: var(--fg-muted);
  text-decoration: none;
  font-size: var(--text-base);
  font-weight: var(--weight-medium);
  border: 1px solid transparent;
  white-space: nowrap;
  overflow: hidden;
  transition:
    background var(--dur-fast) var(--ease-out),
    color var(--dur-fast) var(--ease-out);
}

.sidebar__link:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.sidebar__link--active {
  background: var(--primary-bg);
  color: var(--primary);
  border-color: var(--primary-border);
}

.sidebar__link--active .sidebar__icon,
.sidebar__link--active .sidebar__label {
  color: var(--primary);
}

.sidebar__link--active:hover {
  background: var(--primary-bg);
}

.sidebar__link:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: -2px;
}

.sidebar__icon {
  flex-shrink: 0;
}

.sidebar__label {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  transition: opacity var(--dur-fast) var(--ease-out);
}

.sidebar--collapsed .sidebar__label {
  opacity: 0;
  width: 0;
  pointer-events: none;
}

.sidebar__count {
  font-family: var(--font-mono);
  font-size: var(--text-micro);
  font-weight: var(--weight-semibold);
  color: var(--warn-fg);
  background: var(--warn-bg);
  border: 1px solid var(--warn-border);
  min-width: 19px;
  height: 18px;
  padding: 0 var(--space-1-5);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: var(--radius-full);
  flex-shrink: 0;
}

/* Promoted from the warning default when a counted item is itself an error — a failed task behind
   a dashboard problem, a failed maintenance run (navigation.md). */
.sidebar__count--error {
  color: var(--danger-fg);
  background: var(--danger-bg);
  border-color: var(--danger-border);
}

.spacer {
  flex: 1;
}

.sidebar__demo {
  margin: 0 var(--space-2);
  padding: var(--space-1-5) var(--space-2-5);
  border-radius: var(--radius-md);
  background: var(--primary-bg);
  border: 1px solid var(--primary-border);
  text-align: center;
}

.sidebar__demo-text {
  font-family: var(--font-mono);
  font-size: var(--text-nano);
  font-weight: var(--weight-semibold);
  letter-spacing: 0.08em;
  color: var(--primary);
}

.sidebar--collapsed .sidebar__demo {
  opacity: 0;
}

.sidebar__hint {
  padding: var(--space-2-5) var(--space-2-5) var(--space-1);
  border-top: 1px solid var(--border-subtle);
}

.sidebar__hint-text {
  font-size: var(--text-micro);
  color: var(--fg-faint);
  line-height: 1.6;
  display: block;
}

.sidebar--collapsed .sidebar__hint {
  opacity: 0;
}

kbd {
  font-family: var(--font-mono);
  font-size: var(--text-nano);
  background: var(--surface-3);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-xs);
  padding: 0 var(--space-1);
  color: var(--fg-muted);
}

/* Tablet: icon rail */
@media (max-width: 1024px) {
  .sidebar {
    width: 60px;
    padding: var(--space-3-5) var(--space-1);
  }

  .sidebar__logo,
  .sidebar__label,
  .sidebar__hint,
  .sidebar__count {
    opacity: 0;
    width: 0;
    overflow: hidden;
    pointer-events: none;
  }

  .sidebar__link {
    justify-content: center;
    padding: var(--space-2-5);
    margin: 0;
  }
}

/* Mobile: hide entirely (off-canvas handled by AppShell) */
@media (max-width: 768px) {
  .sidebar {
    position: fixed;
    left: 0;
    top: 0;
    z-index: 50;
    transform: translateX(-100%);
    transition: transform var(--dur-base) var(--ease-out);
    width: 236px !important;
    padding: var(--space-3-5) var(--space-3);
  }

  .sidebar__logo,
  .sidebar__label,
  .sidebar__hint,
  .sidebar__count {
    opacity: 1 !important;
    width: auto !important;
    overflow: visible !important;
    pointer-events: auto !important;
  }

  .sidebar__link {
    justify-content: flex-start !important;
    padding: 0 var(--space-2-5) !important;
    margin: 0 !important;
    min-height: 44px;
  }
}

.sidebar--mobile-open {
  transform: translateX(0) !important;
}
</style>
