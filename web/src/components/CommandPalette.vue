<script setup lang="ts">
import { watch } from 'vue'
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
} from '@lucide/vue'
import { useCommandPalette } from '@/composables/useCommandPalette'
import {
  Command,
  CommandInput,
  CommandList,
  CommandEmpty,
  CommandGroup,
  CommandItem,
  CommandSeparator,
} from '@/components/ui/command'

const { isOpen, close } = useCommandPalette()
const router = useRouter()

const GO_TO_CMDS = [
  { label: 'Go to Dashboard', icon: LayoutDashboard, route: '/' },
  { label: 'Go to Workloads', icon: Boxes, route: '/workloads' },
  { label: 'Go to Containers', icon: Box, route: '/containers' },
  { label: 'Go to Nodes', icon: Server, route: '/nodes' },
  { label: 'Go to Resources', icon: Layers, route: '/resources' },
  { label: 'Go to Maintenance', icon: Wrench, route: '/maintenance' },
  { label: 'Go to Activity', icon: History, route: '/activity' },
  { label: 'Go to Settings', icon: Settings, route: '/settings' },
]

const ACTION_CMDS = [
  { label: 'Refresh image digests (re-check all)', icon: RefreshCw, danger: false, action: () => {} },
]

watch(isOpen, (val) => {
  if (!val) return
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
        <Command class="palette">
          <div class="pal-search">
            <CommandInput
              placeholder="Search workloads, nodes, resources · or type a command…"
              aria-label="Command palette"
            />
          </div>
          <CommandList
            id="pal-list"
            class="pal-results"
          >
            <CommandEmpty class="pal-empty">
              No commands found
            </CommandEmpty>

            <CommandGroup
              heading="Go to"
              class="pal-group"
            >
              <CommandItem
                v-for="cmd in GO_TO_CMDS"
                :key="cmd.label"
                :value="cmd.label"
                class="pal-item"
                @select="navigate(cmd.route)"
              >
                <component
                  :is="cmd.icon"
                  :size="15"
                  :stroke-width="1.75"
                  class="pal-item-icon"
                />
                <span>{{ cmd.label }}</span>
              </CommandItem>
            </CommandGroup>

            <CommandSeparator />

            <CommandGroup
              heading="Actions"
              class="pal-group"
            >
              <CommandItem
                v-for="cmd in ACTION_CMDS"
                :key="cmd.label"
                :value="cmd.label"
                class="pal-item"
                :class="{ 'pal-item--danger': cmd.danger }"
                @select="runAction(cmd.action, cmd.danger)"
              >
                <component
                  :is="cmd.icon"
                  :size="15"
                  :stroke-width="1.75"
                  class="pal-item-icon"
                />
                <span>{{ cmd.label }}</span>
                <span
                  v-if="cmd.danger"
                  class="danger-tag"
                >danger</span>
              </CommandItem>
            </CommandGroup>
          </CommandList>

          <div class="pal-foot">
            <kbd>↵</kbd> select
            <kbd>↑↓</kbd> navigate
            <kbd>Esc</kbd> close
            <span
              class="faint"
              style="margin-left: auto"
            >Destructive commands open a confirmation — they never run on Enter.</span>
          </div>
        </Command>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.palette-backdrop {
  position: fixed;
  inset: 0;
  background: oklch(0 0 0 / 0.45);
  z-index: 50;
  display: flex;
  justify-content: center;
  padding-top: 12vh;
}

.palette {
  width: 560px;
  max-width: 92vw;
  align-self: flex-start;
  background: var(--surface-2);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-xl);
  box-shadow: var(--shadow-pop, 0 8px 32px oklch(0 0 0 / 0.25));
  overflow: hidden;
  display: flex;
  flex-direction: column;
  max-height: 72vh;
}

.pal-search {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 14px 16px;
  border-bottom: 1px solid var(--border-subtle);
}

:deep([cmdk-input-wrapper]) {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 10px;
}

:deep([cmdk-input]) {
  flex: 1;
  background: none;
  border: none;
  outline: none;
  font-size: 15px;
  color: var(--fg);
}

:deep([cmdk-input]::placeholder) {
  color: var(--fg-faint);
}

.pal-results {
  overflow-y: auto;
  flex: 1;
  padding: 6px;
}

:deep([cmdk-group-heading]) {
  font-family: var(--font-cond);
  font-size: 10px;
  text-transform: uppercase;
  letter-spacing: 0.06em;
  color: var(--fg-faint);
  font-weight: 600;
  padding: 8px 10px 4px;
}

.pal-empty {
  padding: 20px 16px;
  text-align: center;
  font-size: 13px;
  color: var(--fg-subtle);
}

:deep([cmdk-item]) {
  display: flex;
  align-items: center;
  gap: 10px;
  height: 36px;
  padding: 0 10px;
  cursor: pointer;
  font-size: 13px;
  color: var(--fg);
  border-radius: var(--radius-md);
}

:deep([cmdk-item][data-selected='true']) {
  background: var(--primary-bg);
  color: var(--primary);
}

:deep([cmdk-item]:hover) {
  background: var(--primary-bg);
  color: var(--primary);
}

.pal-item-icon {
  color: var(--fg-subtle);
  flex: none;
}

:deep([cmdk-item][data-selected='true']) .pal-item-icon {
  color: var(--primary);
}

:deep([cmdk-item]:hover) .pal-item-icon {
  color: var(--primary);
}

.danger-tag {
  margin-left: auto;
  font-family: var(--font-cond);
  font-size: 9px;
  font-weight: 700;
  text-transform: uppercase;
  letter-spacing: 0.05em;
  color: var(--danger-fg);
  background: var(--danger-bg);
  border: 1px solid var(--danger-border);
  border-radius: var(--radius-xs);
  padding: 1px 6px;
}

.pal-foot {
  display: flex;
  align-items: center;
  gap: 16px;
  padding: 9px 14px;
  border-top: 1px solid var(--border-subtle);
  font-size: 11.5px;
  color: var(--fg-subtle);
}

.pal-foot kbd {
  font-family: var(--font-mono);
  font-size: 11px;
  color: var(--fg-muted);
  background: var(--surface-3);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-xs);
  padding: 1px 5px;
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
