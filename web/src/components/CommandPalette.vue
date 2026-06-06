<script setup lang="ts">
import type { Component } from 'vue'
import { computed, nextTick, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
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
import { useCommandPalette } from '@/composables/useCommandPalette'

const { isOpen, close } = useCommandPalette()
const router = useRouter()
const query = ref('')
const selectedIndex = ref(0)
const inputRef = ref<HTMLInputElement | null>(null)

type CommandEntry = {
  group: 'Go to' | 'Actions'
  label: string
  icon: Component
  route?: string
  danger?: boolean
  action?: () => void
}

const GO_TO_CMDS: CommandEntry[] = [
  { group: 'Go to', label: 'Go to Dashboard', icon: LayoutDashboard, route: '/' },
  { group: 'Go to', label: 'Go to Workloads', icon: Boxes, route: '/workloads' },
  { group: 'Go to', label: 'Go to Containers', icon: Box, route: '/containers' },
  { group: 'Go to', label: 'Go to Nodes', icon: Server, route: '/nodes' },
  { group: 'Go to', label: 'Go to Resources', icon: Layers, route: '/resources' },
  { group: 'Go to', label: 'Go to Maintenance', icon: Wrench, route: '/maintenance' },
  { group: 'Go to', label: 'Go to Activity', icon: History, route: '/activity' },
  { group: 'Go to', label: 'Go to Settings', icon: Settings, route: '/settings' },
]

const ACTION_CMDS: CommandEntry[] = [
  { group: 'Actions', label: 'Refresh image digests (re-check all)', icon: RefreshCw, danger: false, action: () => {} },
]

watch(isOpen, (val) => {
  if (!val) return
  query.value = ''
  selectedIndex.value = 0
  void nextTick(() => inputRef.value?.focus())
})

watch(query, () => {
  selectedIndex.value = 0
})

const commands = computed<CommandEntry[]>(() => [...GO_TO_CMDS, ...ACTION_CMDS])

const filteredCommands = computed(() => {
  const normalizedQuery = query.value.trim().toLowerCase()

  return commands.value
    .filter((cmd) => !normalizedQuery || cmd.label.toLowerCase().includes(normalizedQuery))
    .slice(0, 9)
})

const groupedCommands = computed(() => {
  const groups: Array<{ name: CommandEntry['group'], items: CommandEntry[] }> = []

  for (const name of ['Go to', 'Actions'] as const) {
    const items = filteredCommands.value.filter((cmd) => cmd.group === name)
    if (items.length > 0) groups.push({ name, items })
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
  <Teleport to="body">
    <Transition name="palette">
      <div
        v-if="isOpen"
        class="palette-backdrop"
        role="presentation"
        @click.self="close"
      >
        <div
          class="palette"
          role="combobox"
          aria-expanded="true"
          aria-haspopup="listbox"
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
              placeholder="Search workloads, nodes, resources · or type a command…"
              aria-label="Command palette"
              aria-controls="pal-list"
            >
            <span class="kbd">esc</span>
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
              No matches for “{{ query }}”
            </div>

            <div
              v-for="(group, groupIndex) in groupedCommands"
              :key="group.name"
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
            <span><kbd>↑</kbd><kbd>↓</kbd> navigate</span>
            <span><kbd>↵</kbd> select</span>
            <span class="faint">Destructive commands open a confirmation — they never run on Enter.</span>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.palette-backdrop {
  position: fixed;
  inset: 0;
  background: var(--scrim);
  backdrop-filter: blur(2px);
  z-index: 40;
  display: flex;
  align-items: flex-start;
  justify-content: center;
}

.palette {
  position: relative;
  z-index: 51;
  width: 560px;
  max-width: 92vw;
  margin-top: 12vh;
  align-self: flex-start;
  background: var(--surface-2);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-xl);
  box-shadow: var(--shadow-pop);
  overflow: hidden;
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

.palette-enter-active,
.palette-leave-active {
  transition: opacity var(--dur-fast, 140ms) var(--ease-out, ease-out);
}

.palette-enter-active .palette,
.palette-leave-active .palette {
  transition: transform var(--dur-fast, 140ms) var(--ease-out, ease-out);
}

.palette-enter-from,
.palette-leave-to {
  opacity: 0;
}

.palette-enter-from .palette {
  transform: translateY(-6px);
}

.palette-leave-to .palette {
  transform: translateY(-6px);
}
</style>
