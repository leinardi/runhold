<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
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
import { useSidebar } from '@/composables/useSidebar'

const route = useRoute()
const { collapsed } = useSidebar()

const navItems = [
  { name: 'Dashboard', to: '/', routeName: 'dashboard', icon: LayoutDashboard },
  { name: 'Workloads', to: '/workloads', routeName: 'workloads', icon: Boxes },
  { name: 'Containers', to: '/containers', routeName: 'containers', icon: Container },
  { name: 'Resources', to: '/resources/networks', routeName: 'resources', icon: Network },
  { name: 'Nodes', to: '/nodes', routeName: 'nodes', icon: Server },
  { name: 'Maintenance', to: '/maintenance', routeName: 'maintenance', icon: CalendarClock },
  { name: 'Activity', to: '/activity', routeName: 'activity', icon: History },
  { name: 'Settings', to: '/settings', routeName: 'settings', icon: Settings },
]

function isActive(routeName: string): boolean {
  return String(route.name ?? '').startsWith(routeName)
}

const sidebarClass = computed(() => ({
  'sidebar--collapsed': collapsed.value,
}))
</script>

<template>
  <aside
    class="sidebar"
    :class="sidebarClass"
    aria-label="Main"
  >
    <div
      class="sidebar__logo"
      aria-hidden="true"
    >
      <span class="sidebar__logo-drift">Drift</span><span class="sidebar__logo-lock">Lock</span>
    </div>

    <nav
      role="navigation"
      aria-label="Main navigation"
    >
      <ul
        class="sidebar__nav"
        role="list"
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
          >
            <component
              :is="item.icon"
              class="sidebar__icon"
              :size="17"
              :stroke-width="1.75"
            />
            <span class="sidebar__label">{{ item.name }}</span>
          </RouterLink>
        </li>
      </ul>
    </nav>

    <div class="spacer" />

    <div
      class="sidebar__hint"
      aria-hidden="true"
    >
      <span class="sidebar__hint-text">Press <kbd>?</kbd> for shortcuts · <kbd>g</kbd> then a key to navigate</span>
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
  padding: var(--space-4) 0;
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
  padding: var(--space-2) var(--space-4);
  margin-bottom: var(--space-4);
  font-family: var(--font-sans);
  font-weight: 600;
  font-size: var(--text-lg);
  white-space: nowrap;
  overflow: hidden;
}

.sidebar--collapsed .sidebar__logo {
  opacity: 0;
  pointer-events: none;
}

.sidebar__logo-drift {
  color: var(--fg);
}

.sidebar__logo-lock {
  color: var(--primary);
}

.sidebar__nav {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.sidebar__link {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  padding: 10px var(--space-4);
  border-radius: var(--radius-md);
  margin: 0 var(--space-2);
  color: var(--fg-muted);
  text-decoration: none;
  font-size: var(--text-sm);
  font-weight: 500;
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
  overflow: hidden;
  text-overflow: ellipsis;
  transition: opacity var(--dur-fast) var(--ease-out);
}

.sidebar--collapsed .sidebar__label {
  opacity: 0;
  width: 0;
  pointer-events: none;
}

.spacer {
  flex: 1;
}

.sidebar__hint {
  padding: var(--space-3) var(--space-4);
  border-top: 1px solid var(--border-subtle);
}

.sidebar__hint-text {
  font-size: var(--text-sm);
  color: var(--fg-faint);
  white-space: nowrap;
  overflow: hidden;
  display: block;
}

.sidebar--collapsed .sidebar__hint {
  opacity: 0;
}

kbd {
  font-family: var(--font-mono);
  font-size: 11px;
  background: var(--surface-3);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-xs);
  padding: 1px 4px;
}

/* Tablet: icon rail */
@media (max-width: 1024px) {
  .sidebar {
    width: 60px;
  }

  .sidebar__logo,
  .sidebar__label,
  .sidebar__hint {
    opacity: 0;
    width: 0;
    overflow: hidden;
    pointer-events: none;
  }

  .sidebar__link {
    justify-content: center;
    padding: 10px;
    margin: 0 var(--space-1);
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
  }

  .sidebar__logo,
  .sidebar__label,
  .sidebar__hint {
    opacity: 1 !important;
    width: auto !important;
    overflow: visible !important;
    pointer-events: auto !important;
  }

  .sidebar__link {
    justify-content: flex-start !important;
    padding: 10px var(--space-4) !important;
    margin: 0 var(--space-2) !important;
    min-height: 44px;
  }
}

.sidebar--mobile-open {
  transform: translateX(0) !important;
}
</style>
