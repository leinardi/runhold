<script setup lang="ts">
import { ref, watch } from 'vue'
import { X } from '@lucide/vue'

const props = defineProps<{
  open: boolean
  title: string
  data: Record<string, unknown> | null | undefined
  loading?: boolean
}>()

const emit = defineEmits<{
  close: []
}>()

type Tab = 'pretty' | 'raw'
const activeTab = ref<Tab>('pretty')

watch(
  () => props.open,
  (val) => {
    if (val) activeTab.value = 'pretty'
  },
)

function formatJson(obj: unknown): string {
  return JSON.stringify(obj, null, 2)
}
</script>

<template>
  <Teleport to="body">
    <Transition name="drawer">
      <div
        v-if="open"
        class="drawer-backdrop"
        role="presentation"
        @click.self="emit('close')"
      >
        <div
          class="drawer"
          role="dialog"
          :aria-modal="true"
          :aria-label="`Inspect: ${title}`"
        >
          <div class="drawer__header">
            <h2 class="drawer__title">
              Inspect: {{ title }}
            </h2>
            <button
              class="drawer__close"
              aria-label="Close inspect drawer"
              @click="emit('close')"
            >
              <X
                :size="18"
                :stroke-width="1.75"
              />
            </button>
          </div>

          <div class="drawer__tabs">
            <button
              class="drawer__tab"
              :class="{ 'drawer__tab--active': activeTab === 'pretty' }"
              @click="activeTab = 'pretty'"
            >
              Pretty
            </button>
            <button
              class="drawer__tab"
              :class="{ 'drawer__tab--active': activeTab === 'raw' }"
              @click="activeTab = 'raw'"
            >
              Raw JSON
            </button>
          </div>

          <div class="drawer__body">
            <div
              v-if="loading"
              class="drawer__loading"
            >
              Loading…
            </div>
            <pre
              v-else-if="data"
              class="drawer__json"
            >{{ activeTab === 'raw' ? JSON.stringify(data) : formatJson(data) }}</pre>
            <p
              v-else
              class="drawer__empty"
            >
              No data available.
            </p>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.drawer-backdrop {
  position: fixed;
  inset: 0;
  background: oklch(0 0 0 / 0.4);
  z-index: 70;
  display: flex;
  justify-content: flex-end;
}

.drawer {
  background: var(--surface-1);
  border-left: 1px solid var(--border-default);
  width: 480px;
  max-width: 100vw;
  height: 100%;
  display: flex;
  flex-direction: column;
  box-shadow: var(--shadow-xl);
}

.drawer__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--space-4) var(--space-5);
  border-bottom: 1px solid var(--border-subtle);
}

.drawer__title {
  font-size: var(--text-base);
  font-weight: 600;
  color: var(--fg);
  margin: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.drawer__close {
  display: flex;
  align-items: center;
  justify-content: center;
  background: transparent;
  border: none;
  color: var(--fg-muted);
  cursor: pointer;
  border-radius: var(--radius-md);
  padding: 4px;
  flex-shrink: 0;
}

.drawer__close:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.drawer__tabs {
  display: flex;
  gap: 2px;
  padding: var(--space-2) var(--space-5);
  border-bottom: 1px solid var(--border-subtle);
}

.drawer__tab {
  font-size: var(--text-sm);
  font-weight: 500;
  padding: 6px 12px;
  border-radius: var(--radius-md);
  border: none;
  background: transparent;
  color: var(--fg-muted);
  cursor: pointer;
}

.drawer__tab--active {
  background: var(--primary-bg);
  color: var(--primary);
}

.drawer__body {
  flex: 1;
  overflow: auto;
  padding: var(--space-4) var(--space-5);
}

.drawer__json {
  font-family: var(--font-mono);
  font-size: 12px;
  color: var(--fg);
  white-space: pre-wrap;
  word-break: break-all;
  margin: 0;
}

.drawer__loading,
.drawer__empty {
  font-size: var(--text-sm);
  color: var(--fg-muted);
}

.drawer-enter-active,
.drawer-leave-active {
  transition: opacity var(--dur-base) var(--ease-out);
}

.drawer-enter-active .drawer,
.drawer-leave-active .drawer {
  transition: transform var(--dur-base) var(--ease-out);
}

.drawer-enter-from {
  opacity: 0;
}

.drawer-enter-from .drawer {
  transform: translateX(100%);
}

.drawer-leave-to {
  opacity: 0;
}

.drawer-leave-to .drawer {
  transform: translateX(100%);
}
</style>
