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
import type { Component } from 'vue'
import { computed, nextTick, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  LayoutDashboard,
  Boxes,
  Box,
  Server,
  Layers,
  Wrench,
  History,
  Settings,
  RefreshCw,
  Search,
} from '@lucide/vue'
import { DialogContent, DialogOverlay, DialogPortal, DialogRoot } from 'reka-ui'
import { useCommandPalette } from '@/composables/useCommandPalette'

const { t } = useI18n()
const { isOpen, close } = useCommandPalette()
const router = useRouter()
const query = ref('')
const selectedIndex = ref(0)
const inputRef = ref<HTMLInputElement | null>(null)

type GroupKey = 'goto' | 'actions'

type CommandEntry = {
  group: GroupKey
  label: string
  icon: Component
  route?: string
  danger?: boolean
  action?: () => void
}

const GO_TO_CMDS = computed<CommandEntry[]>(() => [
  { group: 'goto', label: t('shell.commandPalette.goto.dashboard'), icon: LayoutDashboard, route: '/' },
  { group: 'goto', label: t('shell.commandPalette.goto.workloads'), icon: Boxes, route: '/workloads' },
  { group: 'goto', label: t('shell.commandPalette.goto.containers'), icon: Box, route: '/containers' },
  { group: 'goto', label: t('shell.commandPalette.goto.nodes'), icon: Server, route: '/nodes' },
  { group: 'goto', label: t('shell.commandPalette.goto.resources'), icon: Layers, route: '/resources' },
  { group: 'goto', label: t('shell.commandPalette.goto.maintenance'), icon: Wrench, route: '/maintenance' },
  { group: 'goto', label: t('shell.commandPalette.goto.activity'), icon: History, route: '/activity' },
  { group: 'goto', label: t('shell.commandPalette.goto.settings'), icon: Settings, route: '/settings' },
])

const ACTION_CMDS = computed<CommandEntry[]>(() => [
  { group: 'actions', label: t('shell.commandPalette.action.refreshDigests'), icon: RefreshCw, danger: false, action: () => {} },
])

watch(isOpen, (val) => {
  if (!val) return
  query.value = ''
  selectedIndex.value = 0
  void nextTick(() => inputRef.value?.focus())
})

watch(query, () => {
  selectedIndex.value = 0
})

const commands = computed<CommandEntry[]>(() => [...GO_TO_CMDS.value, ...ACTION_CMDS.value])

const filteredCommands = computed(() => {
  const normalizedQuery = query.value.trim().toLowerCase()
  return commands.value
    .filter((cmd) => !normalizedQuery || cmd.label.toLowerCase().includes(normalizedQuery))
    .slice(0, 9)
})

const groupedCommands = computed(() => {
  const groups: Array<{ key: GroupKey; name: string; items: CommandEntry[] }> = []
  for (const [key, name] of [
    ['goto', t('shell.commandPalette.group.goto')],
    ['actions', t('shell.commandPalette.group.actions')],
  ] as [GroupKey, string][]) {
    const items = filteredCommands.value.filter((cmd) => cmd.group === key)
    if (items.length > 0) groups.push({ key, name, items })
  }
  return groups
})

function navigate(route: string) {
  void router.push(route)
  close()
}

function runAction(action: () => void, danger: boolean) {
  if (danger) {
    close()
    return
  }
  action()
  close()
}

function runCommand(cmd: CommandEntry) {
  if (cmd.route) {
    navigate(cmd.route)
    return
  }
  runAction(cmd.action ?? (() => {}), Boolean(cmd.danger))
}

function onKeydown(event: KeyboardEvent) {
  const lastIndex = filteredCommands.value.length - 1
  const keyHandlers: Record<string, () => void> = {
    ArrowDown: () => { event.preventDefault(); selectedIndex.value = Math.min(selectedIndex.value + 1, lastIndex) },
    ArrowUp: () => { event.preventDefault(); selectedIndex.value = Math.max(selectedIndex.value - 1, 0) },
    Enter: () => {
      const selected = filteredCommands.value[selectedIndex.value]
      if (!selected) return
      event.preventDefault()
      runCommand(selected)
    },
    Escape: () => { event.preventDefault(); close() },
  }
  keyHandlers[event.key]?.()
}

function flatIndex(groupIndex: number, itemIndex: number) {
  return groupedCommands.value
    .slice(0, groupIndex)
    .reduce((total, group) => total + group.items.length, itemIndex)
}
</script>

<template>
  <DialogRoot
    :open="isOpen"
    @update:open="(val) => !val && close()"
  >
    <DialogPortal>
      <DialogOverlay class="palette-backdrop" />
      <DialogContent
        class="palette"
        :aria-label="t('shell.commandPalette.ariaLabel')"
        @keydown="onKeydown"
      >
        <div class="pal-input">
          <Search
            :size="17"
            :stroke-width="1.75"
            class="faint"
            aria-hidden="true"
          />
          <input
            id="pal-input"
            ref="inputRef"
            v-model="query"
            :placeholder="t('shell.commandPalette.searchPlaceholder')"
            :aria-label="t('shell.commandPalette.searchAriaLabel')"
            aria-controls="pal-list"
            role="combobox"
            aria-expanded="true"
            aria-haspopup="listbox"
          >
          <kbd>esc</kbd>
        </div>
        <div
          id="pal-list"
          class="pal-list"
          role="listbox"
        >
          <div
            v-if="filteredCommands.length === 0"
            class="pal-empty"
          >
            {{ t('shell.commandPalette.noMatches', { query }) }}
          </div>

          <div
            v-for="(group, groupIndex) in groupedCommands"
            :key="group.key"
            class="pal-group"
          >
            <div class="pal-gh">
              {{ group.name }}
            </div>
            <button
              v-for="(cmd, itemIndex) in group.items"
              :key="cmd.label"
              class="pal-item"
              :class="{ active: flatIndex(groupIndex, itemIndex) === selectedIndex }"
              role="option"
              :aria-selected="flatIndex(groupIndex, itemIndex) === selectedIndex"
              @focus="selectedIndex = flatIndex(groupIndex, itemIndex)"
              @mouseenter="selectedIndex = flatIndex(groupIndex, itemIndex)"
              @click="runCommand(cmd)"
            >
              <component
                :is="cmd.icon"
                :size="15"
                :stroke-width="1.75"
                class="faint"
                aria-hidden="true"
              />
              <span class="pl">{{ cmd.label }}</span>
            </button>
          </div>
        </div>

        <div class="pal-foot">
          <span><kbd>↑</kbd><kbd>↓</kbd> {{ t('shell.commandPalette.footer.navigate') }}</span>
          <span><kbd>↵</kbd> {{ t('shell.commandPalette.footer.select') }}</span>
          <span class="faint">{{ t('shell.commandPalette.destructiveNote') }}</span>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>

<style scoped>
.palette-backdrop {
  position: fixed;
  inset: 0;
  background: var(--scrim);
  backdrop-filter: blur(2px);
  z-index: 40;
}

.palette {
  position: fixed;
  top: 12vh;
  left: 50%;
  transform: translateX(-50%);
  z-index: 51;
  width: 560px;
  max-width: 92vw;
  background: var(--surface-2);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-xl);
  box-shadow: var(--shadow-pop);
  overflow: hidden;
  outline: none;
}

.pal-input {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  padding: var(--space-3-5) var(--space-4);
  border-bottom: 1px solid var(--border-subtle);
}

.pal-input input {
  flex: 1;
  background: none;
  border: none;
  outline: none;
  color: var(--fg);
  font-family: var(--font-sans);
  font-size: var(--text-md);
  padding-inline: 2px;
}

.pal-input input::placeholder {
  color: var(--fg-faint);
  opacity: 1;
}

.pal-input .kbd {
  font-family: var(--font-mono);
  font-size: var(--text-nano);
  color: var(--fg-faint);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-xs);
  padding: 1px var(--space-1-5);
}

.pal-list {
  max-height: 56vh;
  overflow: auto;
  padding: var(--space-1-5);
}

.pal-group {
  margin-bottom: var(--space-1);
}

.pal-gh {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
  padding: var(--space-2) var(--space-2-5) var(--space-1);
}

.pal-empty {
  padding: 22px;
  text-align: center;
  color: var(--fg-subtle);
  font-size: var(--text-sm);
}

.pal-item {
  width: 100%;
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  height: 36px;
  padding: 0 var(--space-2-5);
  border-radius: var(--radius-md);
  background: none;
  border: none;
  color: var(--fg);
  font-size: var(--text-sm);
  text-align: left;
}

.pal-item .pl {
  flex: 1;
}

.pal-item.active,
.pal-item:hover {
  background: var(--primary-bg);
  color: var(--primary);
}

.pal-foot {
  display: flex;
  align-items: center;
  gap: var(--space-4);
  padding: var(--space-2-5) var(--space-3-5);
  border-top: 1px solid var(--border-subtle);
  font-size: var(--text-caption);
  color: var(--fg-subtle);
}

.pal-foot > span:not(.faint) {
  white-space: nowrap;
}

.pal-foot kbd {
  font-family: var(--font-mono);
  font-size: var(--text-nano);
  background: var(--surface-3);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-xs);
  padding: 0 var(--space-1);
  color: var(--fg-muted);
}

.pal-foot kbd + kbd {
  margin-left: 2px;
}

.faint {
  color: var(--fg-faint);
}
</style>
