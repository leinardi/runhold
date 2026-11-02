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
import { commandPaletteShortcutLabel, isTypingTarget } from '@/lib/shortcuts'
import {
  useShortcutContext,
  type ShortcutActionKey,
  type ShortcutEntityType,
} from '@/composables/useShortcutContext'

const { t } = useI18n()
const isOpen = ref(false)
const { activeContext } = useShortcutContext()

// Snapshotted when the overlay opens, not read live: activeContext inspects the DOM to decide which
// surface is in charge, and this overlay is itself a dialog — asking again mid-render would answer
// about the overlay rather than about what is behind it.
const context = ref(activeContext())

interface ShortcutRow { keys: string; description: string }
interface ShortcutGroup { id: string; title: string; rows: ShortcutRow[] }

// keyboard-shortcuts.md: the overlay is mandatory and must reflect the current context — a
// shortcut nobody can discover is a shortcut nobody uses. Groups the surface behind this overlay
// does not offer are left out entirely rather than shown greyed, since an inert row teaches the
// operator the wrong thing.
//
// "The surface behind this overlay" is exact: the overlay is itself a dialog, and no contextual key
// fires while a dialog is open. What is listed is what responds once this closes.
//
// Both lookups are spelled out with literal message keys rather than composed from the letter or
// the entity name: a computed key is invisible to the i18n lint, which is what keeps a renamed or
// missing string from reaching an operator as a raw key path.
const actionDescriptions = computed<Record<ShortcutActionKey, string>>(() => ({
  L: t('shell.shortcuts.description.logs'),
  T: t('shell.shortcuts.description.terminal'),
  I: t('shell.shortcuts.description.inspect'),
  R: t('shell.shortcuts.description.restart'),
  D: t('shell.shortcuts.description.refreshDigest'),
  X: t('shell.shortcuts.description.remove'),
}))

const entityLabels = computed<Record<ShortcutEntityType, string>>(() => ({
  workload: t('shell.shortcuts.entity.workload'),
  container: t('shell.shortcuts.entity.container'),
  node: t('shell.shortcuts.entity.node'),
  resource: t('shell.shortcuts.entity.resource'),
}))

const navigationRows = computed<ShortcutRow[]>(() => [
  { keys: 'g d', description: t('shell.shortcuts.description.dashboard') },
  { keys: 'g w', description: t('shell.shortcuts.description.workloads') },
  { keys: 'g c', description: t('shell.shortcuts.description.containers') },
  { keys: 'g n', description: t('shell.shortcuts.description.nodes') },
  { keys: 'g r', description: t('shell.shortcuts.description.resources') },
  { keys: 'g m', description: t('shell.shortcuts.description.maintenance') },
  { keys: 'g a', description: t('shell.shortcuts.description.activity') },
  { keys: 'g s', description: t('shell.shortcuts.description.settings') },
  { keys: '\\', description: t('shell.shortcuts.description.toggleSidebar') },
])

const searchRows = computed<ShortcutRow[]>(() => [
  { keys: commandPaletteShortcutLabel, description: t('shell.shortcuts.description.openCommandPalette') },
  {
    keys: '/',
    // On a surface with no search field the key opens the palette instead, so the row says which
    // of the two it will actually do here rather than promising a field that is not there.
    description: context.value.hasSearch
      ? t('shell.shortcuts.description.focusSearch')
      : t('shell.shortcuts.description.openCommandPalette'),
  },
  { keys: '?', description: t('shell.shortcuts.description.showOverlay') },
])

// Enter is listed only where it does something, in the words of what it does (QA-115).
const enterRows = computed<ShortcutRow[]>(() => {
  if (context.value.openLabel === 'expand') return [{ keys: 'Enter', description: t('shell.shortcuts.description.expandRow') }]
  if (context.value.openLabel === 'open') return [{ keys: 'Enter', description: t('shell.shortcuts.description.openRow') }]
  return []
})

const listRows = computed<ShortcutRow[]>(() => context.value.hasListNav
  ? [
      { keys: 'j', description: t('shell.shortcuts.description.nextRow') },
      { keys: 'k', description: t('shell.shortcuts.description.prevRow') },
      ...enterRows.value,
      { keys: 'Esc', description: t('shell.shortcuts.description.clearFocus') },
    ]
  : [])

const paneRows = computed<ShortcutRow[]>(() => context.value.hasFullScreen
  ? [{ keys: 'F', description: t('shell.shortcuts.description.toggleFullScreen') }]
  : [])

const actionRows = computed<ShortcutRow[]>(() => context.value.actionKeys.map((key) => ({
  keys: key,
  description: actionDescriptions.value[key],
})))

const GROUPS = computed<ShortcutGroup[]>(() => {
  const entityType = context.value.entityType
  const groups: ShortcutGroup[] = [
    { id: 'navigation', title: t('shell.shortcuts.group.navigation'), rows: navigationRows.value },
    { id: 'search', title: t('shell.shortcuts.group.search'), rows: searchRows.value },
    { id: 'list', title: t('shell.shortcuts.group.list'), rows: listRows.value },
    { id: 'pane', title: t('shell.shortcuts.group.pane'), rows: paneRows.value },
  ]

  if (entityType && actionRows.value.length > 0) {
    groups.push({
      id: 'actions',
      title: t('shell.shortcuts.group.actions', { entity: entityLabels.value[entityType] }),
      rows: actionRows.value,
    })
  }

  return groups.filter((group) => group.rows.length > 0)
})

function open() {
  context.value = activeContext()
  isOpen.value = true
}
function close() { isOpen.value = false }

// fallow-ignore-next-line complexity
function onKeydown(e: KeyboardEvent) {
  // Same conflict rule as every other shortcut, terminal panes included: `?` typed into a shell is
  // a character the shell is owed, not a request for this overlay.
  if (e.key === '?' && !isOpen.value && !isTypingTarget()) { open(); return }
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

          <div class="overlay__body">
            <section
              v-for="group in GROUPS"
              :key="group.id"
              class="shortcut-group"
            >
              <h3 class="shortcut-group__title">
                {{ group.title }}
              </h3>
              <div class="overlay__grid">
                <div
                  v-for="row in group.rows"
                  :key="row.keys"
                  class="shortcut-row"
                >
                  <kbd class="shortcut-row__keys">{{ row.keys }}</kbd>
                  <span class="shortcut-row__desc">{{ row.description }}</span>
                </div>
              </div>
            </section>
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

.overlay__body {
  padding: var(--space-4);
  display: flex;
  flex-direction: column;
  gap: var(--space-4);
  max-height: 70vh;
  overflow-y: auto;
}

.shortcut-group__title {
  font-size: var(--text-xs);
  font-weight: 600;
  letter-spacing: 0.04em;
  text-transform: uppercase;
  color: var(--fg-subtle);
  margin: 0 var(--space-3) var(--space-1);
}

.overlay__grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: var(--space-0-5);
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
