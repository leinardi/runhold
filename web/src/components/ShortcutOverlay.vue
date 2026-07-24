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
import { computed, ref, onMounted, onUnmounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { X } from '@lucide/vue'
import { commandPaletteShortcutLabel } from '@/lib/shortcuts'

const { t } = useI18n()
const isOpen = ref(false)

const SHORTCUTS = computed(() => [
  { keys: 'g d', description: t('shell.shortcuts.description.dashboard') },
  { keys: 'g w', description: t('shell.shortcuts.description.workloads') },
  { keys: 'g c', description: t('shell.shortcuts.description.containers') },
  { keys: 'g n', description: t('shell.shortcuts.description.nodes') },
  { keys: 'g r', description: t('shell.shortcuts.description.resources') },
  { keys: 'g m', description: t('shell.shortcuts.description.maintenance') },
  { keys: 'g a', description: t('shell.shortcuts.description.activity') },
  { keys: 'g s', description: t('shell.shortcuts.description.settings') },
  { keys: '\\', description: t('shell.shortcuts.description.toggleSidebar') },
  { keys: commandPaletteShortcutLabel, description: t('shell.shortcuts.description.openCommandPalette') },
  { keys: '?', description: t('shell.shortcuts.description.showOverlay') },
])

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
      <!-- Pointer backdrop has equivalent Escape-key dismissal via the window handler. -->
      <!-- eslint-disable-next-line vuejs-accessibility/click-events-have-key-events, vuejs-accessibility/no-static-element-interactions -->
      <div
        v-if="isOpen"
        class="overlay-backdrop"
        role="dialog"
        aria-modal="true"
        :aria-label="t('shell.shortcuts.ariaLabel')"
        @click.self="close"
      >
        <div class="overlay">
          <div class="overlay__header">
            <h2 class="overlay__title">
              {{ t('shell.shortcuts.title') }}
            </h2>
            <button
              class="overlay__close"
              :aria-label="t('shell.shortcuts.closeAriaLabel')"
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
