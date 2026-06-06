<script setup lang="ts">
import { ref, onMounted, onUnmounted } from 'vue'
import { X } from '@lucide/vue'
import { commandPaletteShortcutLabel } from '@/lib/shortcuts'

const isOpen = ref(false)

const SHORTCUTS = [
  { keys: 'g d', description: 'Go to Dashboard' },
  { keys: 'g w', description: 'Go to Workloads' },
  { keys: 'g c', description: 'Go to Containers' },
  { keys: 'g n', description: 'Go to Nodes' },
  { keys: 'g r', description: 'Go to Resources' },
  { keys: 'g m', description: 'Go to Maintenance' },
  { keys: 'g a', description: 'Go to Activity' },
  { keys: 'g s', description: 'Go to Settings' },
  { keys: '\\', description: 'Toggle sidebar' },
  { keys: commandPaletteShortcutLabel, description: 'Open command palette' },
  { keys: '?', description: 'Show this overlay' },
]

function open() { isOpen.value = true }
function close() { isOpen.value = false }

function isInputActive(): boolean {
  const el = document.activeElement
  const tag = el?.tagName.toLowerCase()
  return tag === 'input' || tag === 'textarea' || Boolean((el as HTMLElement)?.isContentEditable)
}

// fallow-ignore-next-line complexity
function onKeydown(e: KeyboardEvent) {
  if (e.key === '?' && !isOpen.value && !isInputActive()) { open(); return }
  if (e.key === 'Escape' && isOpen.value) close()
}

onMounted(() => window.addEventListener('keydown', onKeydown))
onUnmounted(() => window.removeEventListener('keydown', onKeydown))
</script>

<template>
  <Teleport to="body">
    <Transition name="overlay">
      <div
        v-if="isOpen"
        class="overlay-backdrop"
        role="dialog"
        aria-modal="true"
        aria-label="Keyboard shortcuts"
        @click.self="close"
      >
        <div class="overlay">
          <div class="overlay__header">
            <h2 class="overlay__title">
              Keyboard shortcuts
            </h2>
            <button
              class="overlay__close"
              aria-label="Close shortcuts overlay"
              @click="close"
            >
              <X
                :size="18"
                :stroke-width="1.75"
              />
            </button>
          </div>

          <div class="overlay__grid">
            <div
              v-for="s in SHORTCUTS"
              :key="s.keys"
              class="shortcut-row"
            >
              <kbd class="shortcut-row__keys">{{ s.keys }}</kbd>
              <span class="shortcut-row__desc">{{ s.description }}</span>
            </div>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.overlay-backdrop {
  position: fixed;
  inset: 0;
  background: var(--scrim);
  z-index: 85;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: var(--space-4);
}

.overlay {
  background: var(--surface-1);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-xl);
  width: 100%;
  max-width: 480px;
  box-shadow: var(--shadow-pop);
  overflow: hidden;
}

.overlay__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--space-4) var(--space-5);
  border-bottom: 1px solid var(--border-subtle);
}

.overlay__title {
  font-size: var(--text-base);
  font-weight: 600;
  color: var(--fg);
  margin: 0;
}

.overlay__close {
  display: flex;
  align-items: center;
  justify-content: center;
  background: transparent;
  border: none;
  color: var(--fg-muted);
  cursor: pointer;
  border-radius: var(--radius-md);
  padding: 4px;
}

.overlay__close:hover { background: var(--surface-3); color: var(--fg); }

.overlay__grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: var(--space-0-5);
  padding: var(--space-4);
}

.shortcut-row {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  padding: 8px var(--space-3);
}

.shortcut-row__keys {
  font-family: var(--font-mono);
  font-size: 12px;
  background: var(--surface-3);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-xs);
  padding: 2px 7px;
  white-space: nowrap;
  flex-shrink: 0;
  color: var(--fg-muted);
}

.shortcut-row__desc {
  font-size: var(--text-sm);
  color: var(--fg-muted);
}

.overlay-enter-active,
.overlay-leave-active { transition: opacity var(--dur-base) var(--ease-out); }
.overlay-enter-from,
.overlay-leave-to { opacity: 0; }
</style>
