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
  DemoStateSwitch — demo builds only. Replaces the static "DEMO MODE" badge with the console kit's
  sidebar Demo state switch (Shell.jsx DemoStatePanel): it both marks the build as a demo and lets
  the offline path be driven without a controller to unplug.

  Never rendered or bundled outside VITE_DEMO builds (Sidebar.vue imports it lazily behind the
  flag): no operator-facing control may fake connectivity.

  Built on reka-ui's DropdownMenu radio group, like FacetChip, so dismissal, focus return and radio
  semantics are the primitive's; the menu reuses the .ovf-* family from overflow.css.
-->

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQueryClient } from '@tanstack/vue-query'
import { Check, FlaskConical } from '@lucide/vue'
import {
  DropdownMenuContent,
  DropdownMenuItemIndicator,
  DropdownMenuLabel,
  DropdownMenuPortal,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuRoot,
  DropdownMenuTrigger,
} from 'reka-ui'

import { useSidebar } from '@/composables/useSidebar'
import { demoControllerLost, setDemoControllerLost } from './connectivity'

const { t } = useI18n()
const { collapsed } = useSidebar()

const queryClient = useQueryClient()

const model = computed({
  get: () => (demoControllerLost.value ? 'lost' : 'connected'),
  set: (value: string) => {
    const lost = value === 'lost'
    const recovering = demoControllerLost.value && !lost

    setDemoControllerLost(lost)

    // Queries that exhausted their retries while "offline" stay errored: window-focus refetch is
    // off, and nothing else re-asks. Coming back re-asks every active one, as a reconnect should.
    if (recovering) void queryClient.invalidateQueries()
  },
})
</script>

<template>
  <DropdownMenuRoot>
    <DropdownMenuTrigger as-child>
      <button
        type="button"
        class="demo-btn"
        :class="{ 'demo-btn--collapsed': collapsed }"
        :title="t('shell.sidebar.demoState.title')"
      >
        <FlaskConical
          :size="16"
          :stroke-width="1.75"
          aria-hidden="true"
        />
        <span class="demo-btn__label">{{ t('shell.sidebar.demoState.label') }}</span>
        <span
          class="demo-dot"
          :class="{ 'demo-dot--bad': demoControllerLost }"
          aria-hidden="true"
        />
      </button>
    </DropdownMenuTrigger>

    <DropdownMenuPortal>
      <DropdownMenuContent
        class="ovf-menu demo-menu"
        side="top"
        align="start"
        :side-offset="4"
      >
        <DropdownMenuLabel class="demo-menu__head">
          {{ t('shell.sidebar.demoState.connectivity') }}
        </DropdownMenuLabel>
        <DropdownMenuRadioGroup v-model="model">
          <DropdownMenuRadioItem
            value="connected"
            class="ovf-item demo-menu__item"
          >
            <span
              class="demo-dot"
              aria-hidden="true"
            />
            {{ t('shell.sidebar.demoState.connected') }}
            <span class="ovf-check">
              <DropdownMenuItemIndicator as-child>
                <Check
                  :size="15"
                  aria-hidden="true"
                />
              </DropdownMenuItemIndicator>
            </span>
          </DropdownMenuRadioItem>
          <DropdownMenuRadioItem
            value="lost"
            class="ovf-item demo-menu__item"
          >
            <span
              class="demo-dot demo-dot--bad"
              aria-hidden="true"
            />
            {{ t('shell.sidebar.demoState.unreachable') }}
            <span class="ovf-check">
              <DropdownMenuItemIndicator as-child>
                <Check
                  :size="15"
                  aria-hidden="true"
                />
              </DropdownMenuItemIndicator>
            </span>
          </DropdownMenuRadioItem>
        </DropdownMenuRadioGroup>
        <p class="demo-menu__foot">
          {{ t('shell.sidebar.demoState.footer') }}
        </p>
      </DropdownMenuContent>
    </DropdownMenuPortal>
  </DropdownMenuRoot>
</template>

<style scoped>
.demo-btn {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  width: 100%;
  height: 34px;
  margin-bottom: var(--space-2);
  padding: 0 var(--space-2-5);
  border: 1px dashed var(--border-default);
  border-radius: var(--radius-md);
  background: none;
  color: var(--fg-faint);
  font-family: inherit;
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
  white-space: nowrap;
  overflow: hidden;
  cursor: pointer;
  transition:
    background var(--dur-fast) var(--ease-out),
    color var(--dur-fast) var(--ease-out);
}

.demo-btn:hover,
.demo-btn[data-state='open'] {
  background: var(--surface-3);
  color: var(--fg-muted);
}

.demo-btn:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 0;
}

.demo-btn__label {
  flex: 1;
  text-align: left;
}

/* The icon rail: flask and dot only, like the nav links around it. */
.demo-btn--collapsed {
  justify-content: center;
  gap: var(--space-1-5);
  padding: 0;
}

.demo-btn--collapsed .demo-btn__label {
  display: none;
}

.demo-dot {
  flex: none;
  width: 7px;
  height: 7px;
  border-radius: var(--radius-full);
  background: var(--ok);
}

.demo-dot--bad {
  background: var(--danger);
}

/* Tablet icon rail and mobile off-canvas, matching Sidebar.vue's own breakpoints. */
@media (max-width: 1024px) {
  .demo-btn {
    justify-content: center;
    gap: var(--space-1-5);
    padding: 0;
  }

  .demo-btn__label {
    display: none;
  }
}

@media (max-width: 768px) {
  .demo-btn {
    justify-content: flex-start;
    gap: var(--space-3);
    padding: 0 var(--space-2-5);
  }

  .demo-btn__label {
    display: inline;
  }
}
</style>
