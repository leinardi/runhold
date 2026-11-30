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

<!--
  ResourceTabs — the Resources page's tab strip: one tab per kind with its count, the active one
  selected (QA-183). It scrolls sideways on a narrow screen rather than wrapping. The strip is one
  Tab stop, and the arrow keys, Home and End move between the tabs, opening each (QA-208).
-->

<script setup lang="ts">
import { nextTick, useTemplateRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { RES_TAB_IDS, type ResTab } from '@/pages/resources/kinds'
import { RES_TAB_ICONS } from '@/pages/resources/tabIcons'

const props = defineProps<{
  active: ResTab
  counts: Record<ResTab, number>
}>()

const emit = defineEmits<{
  change: [tab: ResTab]
}>()

const { t } = useI18n()
const tabButtons = useTemplateRef<HTMLButtonElement[]>('tabButtons')

const KEY_STEPS: Record<string, (at: number, last: number) => number> = {
  ArrowRight: (at, last) => (at === last ? 0 : at + 1),
  ArrowLeft: (at, last) => (at === 0 ? last : at - 1),
  Home: () => 0,
  End: (_at, last) => last,
}

// The tablist pattern with automatic activation: the key opens the tab it moves to.
async function onKeydown(event: KeyboardEvent) {
  const step = KEY_STEPS[event.key]
  if (!step) return
  event.preventDefault()
  const next = step(RES_TAB_IDS.indexOf(props.active), RES_TAB_IDS.length - 1)
  emit('change', RES_TAB_IDS[next]!)
  await nextTick()
  tabButtons.value?.[next]?.focus()
}
</script>

<template>
  <div class="resources__tabs">
    <div
      class="tabs"
      role="tablist"
      :aria-label="t('resources.page.tabsAriaLabel')"
    >
      <button
        v-for="tab in RES_TAB_IDS"
        :key="tab"
        ref="tabButtons"
        class="tab"
        :class="{ active: active === tab }"
        type="button"
        role="tab"
        :aria-selected="active === tab"
        :tabindex="active === tab ? 0 : -1"
        @click="emit('change', tab)"
        @keydown="onKeydown"
      >
        <component
          :is="RES_TAB_ICONS[tab]"
          :size="15"
          :stroke-width="1.75"
        />
        <!-- eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys -->
        {{ t(`resources.page.tabs.${tab}`) }}
        <span
          class="faint mono"
        >{{ counts[tab] }}</span>
      </button>
    </div>
  </div>
</template>

<style scoped>
.resources__tabs {
  margin-bottom: var(--space-3-5);
  overflow-x: auto;
  -webkit-overflow-scrolling: touch;
}

.resources__tabs > .tabs {
  min-width: max-content;
}

.tab .mono {
  margin-left: var(--space-0-5);
}

.faint {
  color: var(--fg-faint);
}
</style>
