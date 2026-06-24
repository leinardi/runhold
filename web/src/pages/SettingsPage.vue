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
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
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

const { t } = useI18n()

type Section = 'authentication' | 'rbac' | 'agents' | 'registries' | 'notifications' | 'maintenance' | 'terminal' | 'audit' | 'appearance'

const SECTIONS: { id: Section; icon: typeof Shield }[] = [
  { id: 'authentication', icon: Shield },
  { id: 'rbac', icon: Users },
  { id: 'agents', icon: Radio },
  { id: 'registries', icon: Package },
  { id: 'notifications', icon: Bell },
  { id: 'maintenance', icon: GitBranch },
  { id: 'terminal', icon: SquareTerminal },
  { id: 'audit', icon: Archive },
  { id: 'appearance', icon: Palette },
]

const activeSection = ref<Section>('appearance')
const currentSection = computed(() => SECTIONS.find((s) => s.id === activeSection.value))
// eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
const currentSectionLabel = computed(() => currentSection.value ? t(`settings.page.sections.${currentSection.value.id}`) : activeSection.value)

const { theme, setTheme } = useTheme()
const { density, setDensity } = useDensity()

const mq = window.matchMedia('(prefers-reduced-motion: reduce)')
const reducedMotion = ref(mq.matches)

function applyReducedMotion(value: boolean) {
  if (value) {
    document.documentElement.setAttribute('data-reduce-motion', 'true')
  } else {
    document.documentElement.removeAttribute('data-reduce-motion')
  }
}

function onMqChange(e: MediaQueryListEvent) {
  reducedMotion.value = e.matches
  applyReducedMotion(e.matches)
}

onMounted(() => {
  applyReducedMotion(reducedMotion.value)
  mq.addEventListener('change', onMqChange)
})

onBeforeUnmount(() => {
  mq.removeEventListener('change', onMqChange)
})

function toggleReducedMotion() {
  reducedMotion.value = !reducedMotion.value
  applyReducedMotion(reducedMotion.value)
}
</script>

<template>
  <div class="settings">
    <div class="page-head">
      <div>
        <h1>{{ t('settings.page.heading') }}</h1>
        <p class="sub">
          {{ t('settings.page.sub') }}
        </p>
      </div>
    </div>

    <div class="settings-grid">
      <!-- Left nav -->
      <nav
        class="settings-nav"
        :aria-label="t('settings.page.navAriaLabel')"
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
          <!-- eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys -->
          {{ t(`settings.page.sections.${s.id}`) }}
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
                  {{ t('settings.appearance.theme.label') }}
                </div>
                <div class="set-help">
                  {{ t('settings.appearance.theme.help') }}
                </div>
              </div>
              <div
                class="seg"
                role="radiogroup"
                :aria-label="t('settings.appearance.theme.label')"
              >
                <button
                  role="radio"
                  :aria-checked="theme === 'system'"
                  class="seg-btn"
                  :class="{ on: theme === 'system' }"
                  @click="setTheme('system')"
                >
                  <Monitor :size="14" />{{ t('settings.appearance.theme.system') }}
                </button>
                <button
                  role="radio"
                  :aria-checked="theme === 'light'"
                  class="seg-btn"
                  :class="{ on: theme === 'light' }"
                  @click="setTheme('light')"
                >
                  <Sun :size="14" />{{ t('settings.appearance.theme.light') }}
                </button>
                <button
                  role="radio"
                  :aria-checked="theme === 'dark'"
                  class="seg-btn"
                  :class="{ on: theme === 'dark' }"
                  @click="setTheme('dark')"
                >
                  <Moon :size="14" />{{ t('settings.appearance.theme.dark') }}
                </button>
              </div>
            </div>

            <!-- Reduce motion -->
            <div class="set-row">
              <div>
                <div class="set-label">
                  {{ t('settings.appearance.reduceMotion.label') }}
                </div>
                <div class="set-help">
                  {{ t('settings.appearance.reduceMotion.help') }}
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
                  {{ t('settings.appearance.density.label') }}
                </div>
                <div class="set-help">
                  {{ t('settings.appearance.density.help') }}
                </div>
              </div>
              <div
                class="seg"
                role="radiogroup"
                :aria-label="t('settings.appearance.density.label')"
              >
                <button
                  role="radio"
                  :aria-checked="density === 'comfortable'"
                  class="seg-btn"
                  :class="{ on: density === 'comfortable' }"
                  @click="setDensity('comfortable')"
                >
                  {{ t('settings.appearance.density.comfortable') }}
                </button>
                <button
                  role="radio"
                  :aria-checked="density === 'compact'"
                  class="seg-btn"
                  :class="{ on: density === 'compact' }"
                  @click="setDensity('compact')"
                >
                  {{ t('settings.appearance.density.compact') }}
                </button>
              </div>
            </div>
          </div>
        </template>

        <!-- Placeholder sections -->
        <template v-else>
          <div class="card-b">
            <EmptyState
              variant="plain"
              :heading="currentSectionLabel"
              :body="t('settings.page.placeholderBody')"
            >
              <template #icon>
                <component
                  :is="currentSection?.icon"
                  :size="20"
                  :stroke-width="1.75"
                />
              </template>
            </EmptyState>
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
}

.page-head {
  margin-bottom: var(--space-5);
  line-height: normal;
}

.page-head h1 {
  font-size: var(--text-3xl);
  font-weight: var(--weight-semibold);
  color: var(--fg);
  margin: 0;
  letter-spacing: -0.01em;
}

.sub {
  font-size: var(--text-sm);
  color: var(--fg-subtle);
  margin: 0;
}

.settings-grid {
  display: grid;
  grid-template-columns: 232px 1fr;
  gap: var(--space-4-5);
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
  gap: var(--space-0-5);
}

.set-item {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  height: 34px;
  padding: 0 var(--space-3);
  border-radius: var(--radius-md);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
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
  padding: var(--space-4);
}

.set-row {
  display: flex;
  align-items: center;
  gap: var(--space-5);
  padding: var(--space-4) 0;
  border-bottom: 1px solid var(--border-subtle);
}

.set-row:first-child {
  padding-top: var(--space-1);
}

.set-row:last-child {
  border-bottom: none;
  padding-bottom: var(--space-1);
}

.set-row > div:first-child {
  flex: 1;
}

.set-label {
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
}

.set-help {
  font-size: var(--text-caption);
  color: var(--fg-muted);
  margin-top: var(--space-1);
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
  gap: var(--space-1-5);
  height: 32px;
  padding: 0 var(--space-3);
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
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
  background: var(--fg-on-solid);
}
</style>
