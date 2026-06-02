<script setup lang="ts">
import { computed } from 'vue'
import { ChevronDown, Menu, Search } from '@lucide/vue'
import { useSidebar } from '@/composables/useSidebar'
import { useCommandPalette } from '@/composables/useCommandPalette'
import { useConnectionState } from '@/composables/useConnectionState'

const { toggleMobile } = useSidebar()
const { open: openPalette } = useCommandPalette()
const { isConnected } = useConnectionState()

const healthLabel = computed(() =>
  isConnected.value ? 'Connected' : 'Controller unreachable',
)
</script>

<template>
  <header
    class="topbar"
    role="banner"
  >
    <button
      class="topbar__hamburger"
      aria-label="Open navigation"
      @click="toggleMobile"
    >
      <Menu
        :size="20"
        :stroke-width="1.75"
      />
    </button>

    <button
      class="topbar__health"
      :class="{ 'topbar__health--bad': !isConnected }"
      :aria-label="healthLabel"
      @click="openPalette"
    >
      <span
        class="topbar__health-dot"
        aria-hidden="true"
      />
      <span class="topbar__health-label">{{ healthLabel }}</span>
    </button>

    <div style="flex: 1" />

    <button
      class="topbar__search"
      aria-label="Search or run a command"
      @click="openPalette"
    >
      <Search
        :size="15"
        :stroke-width="1.75"
        class="topbar__search-icon"
      />
      <span class="topbar__search-text">Search or run a command…</span>
      <span class="topbar__kbd-group">
        <span class="topbar__kbd">/</span>
        <span class="topbar__kbd">⌘K</span>
      </span>
    </button>

    <div class="topbar__user">
      <button
        class="topbar__user-chip"
        aria-label="Account: Roberto, Admin"
        title="Roberto · Admin"
      >
        <span
          class="topbar__avatar"
          aria-hidden="true"
        >ro</span>
        <span class="topbar__who">
          <span class="topbar__name">Roberto</span>
          <span class="topbar__role">Admin</span>
        </span>
        <ChevronDown
          :size="14"
          :stroke-width="1.75"
          class="topbar__chevron"
          aria-hidden="true"
        />
      </button>
    </div>
  </header>
</template>

<style scoped>
.topbar {
  display: flex;
  align-items: center;
  gap: 12px;
  height: 54px;
  padding: 0 18px;
  background: color-mix(in oklch, var(--bg-base) 80%, transparent);
  border-bottom: 1px solid var(--border-subtle);
  backdrop-filter: blur(8px);
  position: sticky;
  top: 0;
  z-index: 20;
}

.topbar__hamburger {
  display: none;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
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
  gap: 7px;
  height: 30px;
  padding: 0 11px;
  border: 1px solid var(--border-default);
  border-radius: var(--radius-full);
  background: var(--surface-2);
  color: var(--fg-muted);
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  transition:
    background var(--dur-fast) var(--ease-out),
    color var(--dur-fast) var(--ease-out);
  white-space: nowrap;
  flex-shrink: 0;
}

.topbar__health:hover {
  background: var(--surface-3);
  color: var(--fg);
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

.topbar__health--bad .topbar__health-dot {
  background: var(--danger);
  box-shadow: none;
}

.topbar__health-dot {
  width: 7px;
  height: 7px;
  border-radius: var(--radius-full);
  background: var(--ok);
  box-shadow: 0 0 0 3px var(--ok-bg);
  flex-shrink: 0;
}

.topbar__health-label {
  font-size: 12.5px;
}

.topbar__search {
  display: flex;
  align-items: center;
  gap: 9px;
  flex: 0 1 360px;
  min-width: 240px;
  max-width: 420px;
  height: 34px;
  padding: 0 12px;
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  background: var(--surface-2);
  cursor: pointer;
  color: var(--fg-subtle);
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
  gap: 4px;
  flex-shrink: 0;
}

.topbar__kbd {
  font-family: var(--font-mono);
  font-size: 11px;
  background: var(--surface-2);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-xs);
  padding: 1px 5px;
  color: var(--fg-muted);
}

.topbar__user {
  flex-shrink: 0;
  margin-left: 2px;
}

.topbar__user-chip {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 34px;
  padding: 0 9px 0 5px;
  border: 1px solid var(--border-default);
  border-radius: var(--radius-full);
  background: var(--surface-2);
  cursor: pointer;
  transition:
    background var(--dur-fast) var(--ease-out),
    border-color var(--dur-fast) var(--ease-out);
}

.topbar__user-chip:hover {
  background: var(--surface-3);
  border-color: var(--border-default);
}

.topbar__user-chip:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 0;
}

.topbar__avatar {
  width: 26px;
  height: 26px;
  border-radius: var(--radius-full);
  background: var(--primary-bg);
  color: var(--primary);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 10.5px;
  font-weight: 700;
  font-family: var(--font-sans);
  text-transform: uppercase;
  flex-shrink: 0;
}

.topbar__who {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  line-height: 1.15;
}

.topbar__name {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--fg);
}

.topbar__role {
  font-size: 10.5px;
  color: var(--fg-subtle);
}

.topbar__chevron {
  color: var(--fg-faint);
}

@media (max-width: 768px) {
  .topbar {
    padding: 0 var(--space-4);
  }

  .topbar__hamburger {
    display: flex;
  }

  .topbar__health-label {
    display: none;
  }

  .topbar__who,
  .topbar__chevron {
    display: none;
  }
}
</style>
