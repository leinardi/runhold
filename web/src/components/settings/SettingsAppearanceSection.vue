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
import { Monitor, Sun, Moon } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { useTheme } from '@/composables/useTheme'
import { useDensity } from '@/composables/useDensity'
import { useLocale } from '@/composables/useLocale'
import { Select as SelectRoot, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { SUPPORTED_LOCALES } from '@/i18n'
import { languageName } from '@/lib/languageName'

// The reduced-motion preference is owned by the page, which follows the OS setting for as long as
// Settings is open whichever section is showing; this section only shows and toggles it.
defineProps<{ reducedMotion: boolean }>()
const emit = defineEmits<{ toggleReducedMotion: [] }>()

const { t } = useI18n()
const { theme, setTheme } = useTheme()
const { density, setDensity } = useDensity()
const { locale, setLocale } = useLocale()

function choose(value: unknown) {
  const tag = SUPPORTED_LOCALES.find(supported => supported === value)
  if (tag) void setLocale(tag)
}
</script>

<template>
  <div class="card-b">
    <div class="set-sechead">
      <div>
        <div class="h">
          {{ t('settings.page.sections.appearance') }}
        </div>
        <div class="d">
          {{ t('settings.appearance.desc') }}
        </div>
      </div>
    </div>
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

    <!-- Language -->
    <div class="set-row">
      <div>
        <div class="set-label">
          {{ t('settings.appearance.language.label') }}
        </div>
        <div class="set-help">
          {{ t('settings.appearance.language.help') }}
        </div>
      </div>
      <!-- Every language by its own name, so an operator finds theirs whatever this one is. Choosing
           the one that shows still answers: it stores a detected language, and tries one that failed
           to load again. -->
      <SelectRoot
        :model-value="locale"
        @update:model-value="choose"
      >
        <SelectTrigger
          class="lang-trigger"
          :aria-label="t('settings.appearance.language.label')"
        >
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem
            v-for="tag in SUPPORTED_LOCALES"
            :key="tag"
            :value="tag"
            :lang="tag"
            class="lang-item"
          >
            {{ languageName(tag) }}
          </SelectItem>
        </SelectContent>
      </SelectRoot>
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
        :aria-label="t('settings.appearance.reduceMotion.label')"
        class="switch"
        :class="{ on: reducedMotion }"
        @click="emit('toggleReducedMotion')"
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

<style scoped src="./settingsSection.css"></style>

<style scoped>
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
  padding: 0 var(--space-3-5);
  font-size: var(--text-sm);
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

.lang-trigger {
  width: 200px;
  height: 32px;
  flex: none;
  padding: 0 var(--space-2-5);
  border-color: var(--border-default);
  border-radius: var(--radius-md);
  background: var(--surface-1);
  color: var(--fg);
  font-size: var(--text-sm);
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

/* Phone tap targets: 44 px, the viewports.md minimum. The switch keeps its look; an invisible box
   centred on it takes the taps around it. */
@media (max-width: 768px) {
  .seg-btn,
  .lang-trigger,
  .lang-item {
    min-height: 44px;
  }

  .seg {
    width: 100%;
  }

  .seg-btn {
    flex: 1;
    justify-content: center;
  }

  .switch::before {
    content: "";
    position: absolute;
    top: 50%;
    left: 50%;
    width: 44px;
    height: 44px;
    transform: translate(-50%, -50%);
  }
}
</style>
