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
  SortChip — presentation ORDER for a card grid, not narrowing (visual/badges.md § Filter-bar controls).

  A sort is always set — there is no "unsorted" state — so unlike FacetChip it never takes the
  selected treatment that marks an active filter, and it is quieter at rest (no fill, no border).
  It renders in FilterBar's #sort slot, in the bar's tail apart from the facet run, and is not part
  of the bar's dirty/clear contract: Clear filters must not silently reorder the grid.

  Same reka-ui DropdownMenu radio group and .ovf-menu.fc-menu / .ovf-item menu as FacetChip, so
  keyboard navigation, focus return and dismissal behave identically across the bar.
-->

<script setup lang="ts">
import { computed } from 'vue'
import { MENU_COLLISION_PADDING } from '@/lib/menu'
import { useI18n } from 'vue-i18n'
import { ArrowUpDown, Check, ChevronDown } from '@lucide/vue'
import {
  DropdownMenuContent,
  DropdownMenuItemIndicator,
  DropdownMenuPortal,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuRoot,
  DropdownMenuTrigger,
} from 'reka-ui'

interface SortOption {
  value: string
  label: string
}

const props = defineProps<{
  // What the chip orders ("Sort workloads"), used as the trigger's accessible name. Defaults to a
  // bare "Sort".
  label?: string
  options: readonly SortOption[]
}>()

const { t } = useI18n()

const name = computed(() => props.label ?? t('common.sort.label'))

const model = defineModel<string>({ required: true })

// An unknown value falls back to the first option — the page's default order — rather than to a
// blank chip, since a grid is always in some order.
const selectedLabel = computed(
  () => (props.options.find((o) => o.value === model.value) ?? props.options[0])?.label ?? name.value,
)
</script>

<template>
  <DropdownMenuRoot>
    <DropdownMenuTrigger as-child>
      <button
        type="button"
        class="sort-chip"
        :aria-label="`${name}: ${selectedLabel}`"
      >
        <ArrowUpDown
          class="sort-chip__icon"
          :size="13"
          aria-hidden="true"
        />
        {{ selectedLabel }}
        <ChevronDown
          :size="13"
          aria-hidden="true"
        />
      </button>
    </DropdownMenuTrigger>

    <DropdownMenuPortal>
      <DropdownMenuContent
        class="ovf-menu fc-menu"
        align="end"
        :collision-padding="MENU_COLLISION_PADDING"
        :side-offset="6"
      >
        <DropdownMenuRadioGroup v-model="model">
          <DropdownMenuRadioItem
            v-for="option in options"
            :key="option.value"
            :value="option.value"
            class="ovf-item"
          >
            <span class="fc-label">{{ option.label }}</span>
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
      </DropdownMenuContent>
    </DropdownMenuPortal>
  </DropdownMenuRoot>
</template>

<style scoped>
/* badges.css .chip + .chip.sort: the chip shape, minus the fill and border at rest. */
.sort-chip {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: 30px;
  padding: 0 var(--space-2);
  font-family: inherit;
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
  border-radius: var(--radius-full);
  border: 1px solid transparent;
  background: none;
  color: var(--fg-muted);
  cursor: pointer;
  white-space: nowrap;
  transition:
    background var(--dur-fast) var(--ease-out),
    color var(--dur-fast) var(--ease-out),
    border-color var(--dur-fast) var(--ease-out);
}

.sort-chip:hover {
  background: var(--surface-3);
  border-color: var(--border-default);
  color: var(--fg);
}

.sort-chip__icon {
  color: var(--fg-faint);
}

.sort-chip:hover .sort-chip__icon {
  color: var(--fg-muted);
}

.sort-chip:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 0;
}
</style>
