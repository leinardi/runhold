<script setup lang="ts">
import { Menu, Search } from '@lucide/vue'
import { useSidebar } from '@/composables/useSidebar'

const { toggleMobile } = useSidebar()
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

    <div
      class="topbar__search-trigger"
      role="button"
      tabindex="0"
      aria-label="Search or open command palette (Ctrl+K)"
    >
      <Search
        :size="16"
        :stroke-width="1.75"
        class="topbar__search-icon"
      />
      <span class="topbar__search-text">Search…</span>
      <kbd class="topbar__search-kbd">⌘K</kbd>
    </div>

    <div class="topbar__right">
      <div
        class="topbar__health"
        aria-label="Controller status: connected"
      >
        <span
          class="topbar__health-dot"
          aria-hidden="true"
        />
      </div>
      <div
        class="topbar__user"
        aria-label="User menu"
      >
        <div
          class="topbar__avatar"
          aria-hidden="true"
        >
          U
        </div>
      </div>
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

.topbar__search-trigger {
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
}

.topbar__search-trigger:hover {
  border-color: var(--border-default);
}

.topbar__search-trigger:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 0;
}

.topbar__search-icon {
  flex-shrink: 0;
}

.topbar__search-text {
  flex: 1;
  font-size: var(--text-sm);
}

.topbar__search-kbd {
  font-family: var(--font-mono);
  font-size: 11px;
  background: var(--surface-2);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-xs);
  padding: 1px 5px;
  color: var(--fg-muted);
}

.topbar__right {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  margin-left: auto;
}

.topbar__health {
  display: flex;
  align-items: center;
}

.topbar__health-dot {
  width: 8px;
  height: 8px;
  border-radius: var(--radius-full);
  background: var(--ok);
}

.topbar__avatar {
  width: 30px;
  height: 30px;
  border-radius: var(--radius-full);
  background: var(--primary-bg);
  border: 1px solid var(--primary-border);
  color: var(--primary);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: var(--text-sm);
  font-weight: 600;
  cursor: pointer;
}

@media (max-width: 768px) {
  .topbar {
    padding: 0 var(--space-4);
  }

  .topbar__hamburger {
    display: flex;
  }
}
</style>
