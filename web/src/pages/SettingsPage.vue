<script setup lang="ts">
import { ref } from 'vue'
import {
  Shield,
  Users,
  Radio,
  Package,
  Bell,
  GitBranch,
  SquareTerminal,
  Archive,
  Palette,
  Monitor,
  Sun,
  Moon,
} from '@lucide/vue'
import { useTheme } from '@/composables/useTheme'
import { useDensity } from '@/composables/useDensity'
import EmptyState from '@/components/EmptyState.vue'

type Section = 'authentication' | 'rbac' | 'agents' | 'registries' | 'notifications' | 'maintenance' | 'terminal' | 'audit' | 'appearance'

const SECTIONS: { id: Section; label: string; icon: typeof Shield }[] = [
  { id: 'authentication', label: 'Authentication', icon: Shield },
  { id: 'rbac', label: 'RBAC', icon: Users },
  { id: 'agents', label: 'Agents', icon: Radio },
  { id: 'registries', label: 'Registries', icon: Package },
  { id: 'notifications', label: 'Notifications', icon: Bell },
  { id: 'maintenance', label: 'Maintenance config source', icon: GitBranch },
  { id: 'terminal', label: 'Terminal policy', icon: SquareTerminal },
  { id: 'audit', label: 'Audit sinks', icon: Archive },
  { id: 'appearance', label: 'Appearance', icon: Palette },
]

const activeSection = ref<Section>('appearance')

const { theme, setTheme } = useTheme()
const { density, setDensity } = useDensity()
const reducedMotion = ref(window.matchMedia('(prefers-reduced-motion: reduce)').matches)

function toggleReducedMotion() {
  reducedMotion.value = !reducedMotion.value
  document.documentElement.dataset.reducedMotion = reducedMotion.value ? '1' : ''
}
</script>

<template>
  <div class="settings">
    <div class="page-head">
      <div>
        <h1>Settings</h1>
        <p class="sub">
          Cluster-wide configuration · most operators rarely need to be here
        </p>
      </div>
    </div>

    <div class="settings-grid">
      <!-- Left nav -->
      <nav
        class="settings-nav"
        aria-label="Settings sections"
      >
        <button
          v-for="s in SECTIONS"
          :key="s.id"
          class="set-item"
          :class="{ active: activeSection === s.id }"
          :aria-current="activeSection === s.id ? 'true' : undefined"
          @click="activeSection = s.id"
        >
          <component
            :is="s.icon"
            :size="16"
            :stroke-width="1.75"
          />
          {{ s.label }}
        </button>
      </nav>

      <!-- Panel -->
      <div class="card settings-panel">
        <!-- Appearance section -->
        <template v-if="activeSection === 'appearance'">
          <div class="card-b">
            <!-- Theme -->
            <div class="set-row">
              <div>
                <div class="set-label">
                  Theme
                </div>
                <div class="set-help">
                  System follows your device appearance; Light and Dark override it.
                </div>
              </div>
              <div
                class="seg"
                role="radiogroup"
                aria-label="Theme"
              >
                <button
                  role="radio"
                  :aria-checked="theme === 'system'"
                  class="seg-btn"
                  :class="{ on: theme === 'system' }"
                  @click="setTheme('system')"
                >
                  <Monitor :size="14" />System
                </button>
                <button
                  role="radio"
                  :aria-checked="theme === 'light'"
                  class="seg-btn"
                  :class="{ on: theme === 'light' }"
                  @click="setTheme('light')"
                >
                  <Sun :size="14" />Light
                </button>
                <button
                  role="radio"
                  :aria-checked="theme === 'dark'"
                  class="seg-btn"
                  :class="{ on: theme === 'dark' }"
                  @click="setTheme('dark')"
                >
                  <Moon :size="14" />Dark
                </button>
              </div>
            </div>

            <!-- Reduce motion -->
            <div class="set-row">
              <div>
                <div class="set-label">
                  Reduce motion
                </div>
                <div class="set-help">
                  Skeleton shimmer and transitions degrade to fades; drawers appear instantly. Defaults to your system preference.
                </div>
              </div>
              <button
                role="switch"
                :aria-checked="reducedMotion"
                class="switch"
                :class="{ on: reducedMotion }"
                @click="toggleReducedMotion"
              >
                <span class="knob" />
              </button>
            </div>

            <!-- Density -->
            <div class="set-row">
              <div>
                <div class="set-label">
                  Density
                </div>
                <div class="set-help">
                  Comfortable spacing suits most operators; compact fits more rows on screen.
                </div>
              </div>
              <div
                class="seg"
                role="radiogroup"
                aria-label="Density"
              >
                <button
                  role="radio"
                  :aria-checked="density === 'comfortable'"
                  class="seg-btn"
                  :class="{ on: density === 'comfortable' }"
                  @click="setDensity('comfortable')"
                >
                  Comfortable
                </button>
                <button
                  role="radio"
                  :aria-checked="density === 'compact'"
                  class="seg-btn"
                  :class="{ on: density === 'compact' }"
                  @click="setDensity('compact')"
                >
                  Compact
                </button>
              </div>
            </div>
          </div>
        </template>

        <!-- Placeholder sections -->
        <template v-else>
          <div class="card-b">
            <EmptyState
              :heading="SECTIONS.find((s) => s.id === activeSection)?.label ?? activeSection"
              body="This section is part of the settings information architecture from the spec. Appearance is wired up; the rest are placeholders for the real configuration surfaces."
            />
          </div>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.settings {
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
}

.page-head {
  line-height: normal;
}

.page-head h1 {
  font-size: 24px;
  font-weight: 600;
  color: var(--fg);
  margin: 0;
  letter-spacing: -0.01em;
}

.sub {
  font-size: 13px;
  color: var(--fg-subtle);
  margin: 0;
}

.settings-grid {
  display: grid;
  grid-template-columns: 232px 1fr;
  gap: 18px;
  align-items: start;
}

@media (max-width: 768px) {
  .settings-grid {
    grid-template-columns: 1fr;
  }
}

.settings-nav {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.set-item {
  display: flex;
  align-items: center;
  gap: 10px;
  height: 34px;
  padding: 0 11px;
  border-radius: var(--radius-md);
  font-size: 13px;
  font-weight: 500;
  color: var(--fg-muted);
  background: none;
  border: 1px solid transparent;
  text-align: left;
  cursor: pointer;
  width: 100%;
}

.set-item:hover {
  background: var(--surface-2);
  color: var(--fg);
}

.set-item.active {
  background: var(--surface-2);
  color: var(--fg);
  border-color: var(--border-subtle);
}

.card {
  background: var(--surface-2);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  overflow: hidden;
}

.settings-panel {
  min-height: 280px;
}

.card-b {
  padding: 15px;
}

.set-row {
  display: flex;
  align-items: center;
  gap: 20px;
  padding: 16px 0;
  border-bottom: 1px solid var(--border-subtle);
}

.set-row:first-child {
  padding-top: 4px;
}

.set-row:last-child {
  border-bottom: none;
  padding-bottom: 4px;
}

.set-row > div:first-child {
  flex: 1;
}

.set-label {
  font-size: 13.5px;
  font-weight: 600;
}

.set-help {
  font-size: 12px;
  color: var(--fg-subtle);
  margin-top: 3px;
  line-height: 1.5;
  max-width: 420px;
}

.seg {
  display: inline-flex;
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  overflow: hidden;
  background: var(--surface-1);
  flex: none;
}

.seg-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 13px;
  font-size: 12.5px;
  font-weight: 600;
  background: none;
  border: none;
  color: var(--fg-muted);
  border-right: 1px solid var(--border-subtle);
  cursor: pointer;
  white-space: nowrap;
}

.seg-btn:last-child {
  border-right: none;
}

.seg-btn.on {
  background: var(--primary-bg);
  color: var(--primary);
}

.switch {
  width: 42px;
  height: 24px;
  border-radius: var(--radius-full);
  background: var(--surface-4, var(--surface-3));
  border: 1px solid var(--border-default);
  position: relative;
  cursor: pointer;
  transition: background var(--dur-fast);
  flex: none;
}

.switch .knob {
  position: absolute;
  top: 2px;
  left: 2px;
  width: 18px;
  height: 18px;
  border-radius: 50%;
  background: var(--fg-subtle);
  transition:
    transform var(--dur-fast),
    background var(--dur-fast);
}

.switch.on {
  background: var(--primary);
  border-color: var(--primary);
}

.switch.on .knob {
  transform: translateX(18px);
  background: #fff;
}
</style>
