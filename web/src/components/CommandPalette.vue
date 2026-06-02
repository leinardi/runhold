<script setup lang="ts">
import { ref, computed, watch, nextTick } from 'vue'
import { useRouter } from 'vue-router'
import { Search, LayoutDashboard, Boxes, Box, Server, Layers, Wrench, Activity, Settings } from '@lucide/vue'
import { useCommandPalette } from '@/composables/useCommandPalette'

const { isOpen, close } = useCommandPalette()
const router = useRouter()

const query = ref('')
const selectedIdx = ref(0)
const inputRef = ref<HTMLInputElement | null>(null)

const STATIC_COMMANDS = [
  { label: 'Dashboard', description: 'Go to dashboard', icon: LayoutDashboard, action: () => router.push('/') },
  { label: 'Workloads', description: 'Browse services', icon: Boxes, action: () => router.push('/workloads') },
  { label: 'Containers', description: 'Browse containers', icon: Box, action: () => router.push('/containers') },
  { label: 'Nodes', description: 'Browse nodes', icon: Server, action: () => router.push('/nodes') },
  { label: 'Resources', description: 'Networks, volumes, configs', icon: Layers, action: () => router.push('/resources/networks') },
  { label: 'Maintenance', description: 'Maintenance jobs', icon: Wrench, action: () => router.push('/maintenance') },
  { label: 'Activity', description: 'Audit log', icon: Activity, action: () => router.push('/activity') },
  { label: 'Settings', description: 'App settings', icon: Settings, action: () => router.push('/settings') },
]

const filtered = computed(() => {
  if (!query.value.trim()) return STATIC_COMMANDS
  const q = query.value.toLowerCase()
  return STATIC_COMMANDS.filter(
    (c) => c.label.toLowerCase().includes(q) || c.description.toLowerCase().includes(q),
  )
})

watch(filtered, () => { selectedIdx.value = 0 })

watch(isOpen, async (val) => {
  if (val) {
    query.value = ''
    selectedIdx.value = 0
    await nextTick()
    inputRef.value?.focus()
  }
})

function execute(idx: number) {
  const cmd = filtered.value[idx]
  if (cmd) {
    cmd.action()
    close()
  }
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    selectedIdx.value = Math.min(selectedIdx.value + 1, filtered.value.length - 1)
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    selectedIdx.value = Math.max(selectedIdx.value - 1, 0)
  } else if (e.key === 'Enter') {
    e.preventDefault()
    execute(selectedIdx.value)
  } else if (e.key === 'Escape') {
    close()
  }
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
          aria-label="Command palette"
          aria-haspopup="listbox"
          :aria-expanded="true"
        >
          <div class="palette__search">
            <Search
              class="palette__search-icon"
              :size="16"
              :stroke-width="1.75"
              aria-hidden="true"
            />
            <input
              ref="inputRef"
              v-model="query"
              class="palette__input"
              placeholder="Type a command or search…"
              aria-label="Search commands"
              type="search"
              autocomplete="off"
              @keydown="onKeydown"
            >
            <kbd class="palette__esc">Esc</kbd>
          </div>

          <ul
            class="palette__list"
            role="listbox"
            aria-label="Commands"
          >
            <li
              v-for="(cmd, idx) in filtered"
              :key="cmd.label"
              class="palette__item"
              :class="{ 'palette__item--selected': selectedIdx === idx }"
              role="option"
              :aria-selected="selectedIdx === idx"
              @click="execute(idx)"
              @mousemove="selectedIdx = idx"
            >
              <component
                :is="cmd.icon"
                class="palette__item-icon"
                :size="15"
                :stroke-width="1.75"
                aria-hidden="true"
              />
              <span class="palette__item-label">{{ cmd.label }}</span>
              <span class="palette__item-desc">{{ cmd.description }}</span>
            </li>
            <li
              v-if="!filtered.length"
              class="palette__empty"
              role="option"
              aria-selected="false"
            >
              No commands found
            </li>
          </ul>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.palette-backdrop {
  position: fixed;
  inset: 0;
  background: oklch(0 0 0 / 0.5);
  z-index: 90;
  display: flex;
  align-items: flex-start;
  justify-content: center;
  padding-top: 15vh;
}

.palette {
  background: var(--surface-1);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-xl);
  width: 100%;
  max-width: 560px;
  box-shadow: var(--shadow-xl);
  overflow: hidden;
  margin: 0 var(--space-4);
}

.palette__search {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  padding: var(--space-4);
  border-bottom: 1px solid var(--border-subtle);
}

.palette__search-icon { color: var(--fg-faint); flex-shrink: 0; }

.palette__input {
  flex: 1;
  background: transparent;
  border: none;
  outline: none;
  font-size: var(--text-base);
  color: var(--fg);
}

.palette__input::placeholder { color: var(--fg-faint); }

.palette__esc {
  font-family: var(--font-mono);
  font-size: 11px;
  background: var(--surface-3);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-xs);
  padding: 1px 5px;
  color: var(--fg-faint);
  flex-shrink: 0;
}

.palette__list {
  list-style: none;
  margin: 0;
  padding: var(--space-2);
  max-height: 360px;
  overflow-y: auto;
}

.palette__item {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  padding: 10px var(--space-3);
  border-radius: var(--radius-md);
  cursor: pointer;
}

.palette__item--selected {
  background: var(--primary-bg);
  color: var(--primary);
}

.palette__item-icon { flex-shrink: 0; color: var(--fg-muted); }
.palette__item--selected .palette__item-icon { color: var(--primary); }

.palette__item-label {
  font-size: var(--text-sm);
  font-weight: 500;
  color: var(--fg);
  flex: 1;
}

.palette__item--selected .palette__item-label { color: var(--primary); }

.palette__item-desc {
  font-size: var(--text-xs);
  color: var(--fg-faint);
}

.palette__item--selected .palette__item-desc { color: var(--primary); opacity: 0.7; }

.palette__empty {
  padding: 20px;
  text-align: center;
  font-size: var(--text-sm);
  color: var(--fg-faint);
}

.palette-enter-active,
.palette-leave-active {
  transition: opacity var(--dur-base) var(--ease-out);
}

.palette-enter-active .palette,
.palette-leave-active .palette {
  transition: transform var(--dur-base) var(--ease-out);
}

.palette-enter-from { opacity: 0; }
.palette-enter-from .palette { transform: translateY(-8px) scale(0.98); }
.palette-leave-to { opacity: 0; }
.palette-leave-to .palette { transform: translateY(-4px) scale(0.99); }
</style>
