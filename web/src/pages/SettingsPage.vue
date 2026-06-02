<script setup lang="ts">
import { ref } from 'vue'
import { useTheme } from '@/composables/useTheme'
import { useDensity } from '@/composables/useDensity'
import EmptyState from '@/components/EmptyState.vue'

type SettingsSection =
  | 'appearance'
  | 'authentication'
  | 'rbac'
  | 'agents'
  | 'registries'
  | 'notifications'
  | 'maintenance-config'
  | 'terminal-policy'
  | 'audit-sinks'

const activeSection = ref<SettingsSection>('appearance')

const { theme, setTheme } = useTheme()
const { density, setDensity } = useDensity()

const reduceMotion = ref(
  localStorage.getItem('driftlock.reduceMotion') === 'true' ||
  window.matchMedia('(prefers-reduced-motion: reduce)').matches,
)

function toggleReduceMotion() {
  reduceMotion.value = !reduceMotion.value
  document.documentElement.setAttribute('data-reduce-motion', String(reduceMotion.value))
  localStorage.setItem('driftlock.reduceMotion', String(reduceMotion.value))
}

const navItems: { key: SettingsSection; label: string }[] = [
  { key: 'appearance', label: 'Appearance' },
  { key: 'authentication', label: 'Authentication' },
  { key: 'rbac', label: 'RBAC' },
  { key: 'agents', label: 'Agents' },
  { key: 'registries', label: 'Registries' },
  { key: 'notifications', label: 'Notifications' },
  { key: 'maintenance-config', label: 'Maintenance config' },
  { key: 'terminal-policy', label: 'Terminal policy' },
  { key: 'audit-sinks', label: 'Audit sinks' },
]
</script>

<template>
  <div class="settings">
    <header class="settings__header">
      <h1 class="settings__title">
        Settings
      </h1>
    </header>

    <div class="settings-grid">
      <nav
        class="settings-nav"
        aria-label="Settings navigation"
      >
        <button
          v-for="item in navItems"
          :key="item.key"
          class="settings-nav__item"
          :class="{ 'settings-nav__item--active': activeSection === item.key }"
          @click="activeSection = item.key"
        >
          {{ item.label }}
        </button>
      </nav>

      <div class="settings-pane">
        <!-- Appearance -->
        <template v-if="activeSection === 'appearance'">
          <section class="pane-section">
            <h2 class="pane-section__title">
              Appearance
            </h2>

            <div class="setting-group">
              <div class="setting-group__label">
                Theme
              </div>
              <div
                class="radio-group"
                role="radiogroup"
                aria-label="Theme"
              >
                <label
                  v-for="opt in ['system', 'dark', 'light']"
                  :key="opt"
                  class="radio-option"
                  :class="{ 'radio-option--active': theme === opt }"
                >
                  <input
                    type="radio"
                    name="theme"
                    :value="opt"
                    :checked="theme === opt"
                    class="radio-option__input"
                    @change="setTheme(opt as 'system' | 'dark' | 'light')"
                  >
                  <span class="radio-option__label">{{ opt.charAt(0).toUpperCase() + opt.slice(1) }}</span>
                </label>
              </div>
            </div>

            <div class="setting-group">
              <div class="setting-group__label">
                Density
              </div>
              <div
                class="radio-group"
                role="radiogroup"
                aria-label="Density"
              >
                <label
                  v-for="opt in ['comfortable', 'compact']"
                  :key="opt"
                  class="radio-option"
                  :class="{ 'radio-option--active': density === opt }"
                >
                  <input
                    type="radio"
                    name="density"
                    :value="opt"
                    :checked="density === opt"
                    class="radio-option__input"
                    @change="setDensity(opt as 'comfortable' | 'compact')"
                  >
                  <span class="radio-option__label">{{ opt.charAt(0).toUpperCase() + opt.slice(1) }}</span>
                </label>
              </div>
            </div>

            <div class="setting-group">
              <div class="setting-group__label">
                Reduce motion
              </div>
              <button
                class="toggle"
                :class="{ 'toggle--on': reduceMotion }"
                role="switch"
                :aria-checked="reduceMotion"
                aria-label="Reduce motion"
                @click="toggleReduceMotion"
              >
                <span class="toggle__thumb" />
              </button>
            </div>
          </section>
        </template>

        <!-- Stub sections -->
        <template v-else>
          <section class="pane-section">
            <h2 class="pane-section__title">
              {{ navItems.find(n => n.key === activeSection)?.label }}
            </h2>
            <EmptyState
              heading="Coming soon"
              body="This settings section will be available in a future release."
            />
          </section>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.settings {
  display: flex;
  flex-direction: column;
  gap: var(--space-6);
}

.settings__header {
  display: flex;
  align-items: center;
}

.settings__title {
  font-size: var(--text-2xl);
  font-weight: 700;
  color: var(--fg);
  margin: 0;
}

.settings-grid {
  display: grid;
  grid-template-columns: 232px 1fr;
  gap: var(--space-6);
  align-items: start;
}

.settings-nav {
  display: flex;
  flex-direction: column;
  gap: 2px;
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  padding: var(--space-2);
}

.settings-nav__item {
  text-align: left;
  padding: 8px 12px;
  font-size: var(--text-sm);
  font-weight: 500;
  color: var(--fg-muted);
  background: transparent;
  border: none;
  border-radius: var(--radius-md);
  cursor: pointer;
  transition: background var(--dur-fast) var(--ease-out), color var(--dur-fast) var(--ease-out);
}

.settings-nav__item:hover { background: var(--surface-3); color: var(--fg); }
.settings-nav__item--active { background: var(--primary-bg); color: var(--primary); }

.settings-pane {
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  padding: var(--space-6);
}

.pane-section {
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
}

.pane-section__title {
  font-size: var(--text-lg);
  font-weight: 600;
  color: var(--fg);
  margin: 0;
  padding-bottom: var(--space-4);
  border-bottom: 1px solid var(--border-subtle);
}

.setting-group {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-4);
}

.setting-group__label {
  font-size: var(--text-sm);
  font-weight: 500;
  color: var(--fg);
}

.radio-group {
  display: flex;
  gap: var(--space-2);
}

.radio-option {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 6px 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-default);
  background: var(--surface-3);
  color: var(--fg-muted);
  font-size: var(--text-sm);
  cursor: pointer;
  transition: background var(--dur-fast) var(--ease-out), color var(--dur-fast) var(--ease-out);
}

.radio-option--active {
  background: var(--primary-bg);
  border-color: var(--primary-border);
  color: var(--primary);
}

.radio-option__input {
  position: absolute;
  width: 1px;
  height: 1px;
  padding: 0;
  margin: -1px;
  overflow: hidden;
  clip: rect(0, 0, 0, 0);
  white-space: nowrap;
  border: 0;
}

.toggle {
  width: 42px;
  height: 24px;
  background: var(--surface-3);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-full);
  cursor: pointer;
  position: relative;
  transition: background var(--dur-base) var(--ease-out);
  flex-shrink: 0;
}

.toggle--on {
  background: var(--primary);
  border-color: var(--primary);
}

.toggle__thumb {
  position: absolute;
  top: 2px;
  left: 2px;
  width: 18px;
  height: 18px;
  background: oklch(1 0 0);
  border-radius: var(--radius-full);
  transition: transform var(--dur-base) var(--ease-out);
}

.toggle--on .toggle__thumb {
  transform: translateX(18px);
}

@media (max-width: 768px) {
  .settings-grid {
    grid-template-columns: 1fr;
  }
}
</style>
