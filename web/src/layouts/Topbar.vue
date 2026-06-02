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
  isConnected.value ? 'Controller connected' : 'Controller unreachable',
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
        aria-label="Account: roberto, Operator"
        title="roberto · Operator"
      >
        <span
          class="topbar__avatar"
          aria-hidden="true"
        >ro</span>
        <span class="topbar__who">
          <span class="topbar__name">roberto</span>
          <span class="topbar__role">Operator</span>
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
  gap: var(--space-3);
  height: 52px;
  padding: 0 var(--space-6);
  background: var(--surface-1);
  border-bottom: 1px solid var(--border-subtle);
  backdrop-filter: blur(12px);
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
  gap: 6px;
  height: 28px;
  padding: 0 10px;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-full);
  background: transparent;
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
  border-color: var(--warn-border);
  color: var(--warn);
}

.topbar__health--bad .topbar__health-dot {
  background: var(--warn);
}

.topbar__health-dot {
  width: 7px;
  height: 7px;
  border-radius: var(--radius-full);
  background: var(--ok);
  flex-shrink: 0;
}

.topbar__health-label {
  font-size: 12.5px;
}

.topbar__search {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  flex: 1;
  max-width: 480px;
  height: 34px;
  padding: 0 var(--space-3);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  background: var(--surface-3);
  cursor: pointer;
  color: var(--fg-faint);
  text-align: left;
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
}

.topbar__user-chip {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  height: 34px;
  padding: 0 var(--space-2) 0 var(--space-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  background: transparent;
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
  width: 28px;
  height: 28px;
  border-radius: var(--radius-full);
  background: var(--primary-bg);
  border: 1px solid var(--primary-border);
  color: var(--primary);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 11px;
  font-weight: 700;
  font-family: var(--font-sans);
  flex-shrink: 0;
}

.topbar__who {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  line-height: 1.2;
}

.topbar__name {
  font-size: var(--text-sm);
  font-weight: 500;
  color: var(--fg);
}

.topbar__role {
  font-size: 11px;
  color: var(--fg-faint);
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
