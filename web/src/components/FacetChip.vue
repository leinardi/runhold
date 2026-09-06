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
  FacetChip — role 3 of the filter bar: a single-select menu for an axis with many values
  (Type, Project, Node, Role, Time range). See docs/design_system/preview/filter-bar.html.

  Distinct from FilterChip.vue, which is role 4: an independent boolean toggle. This one is one
  value out of many, AND-ed with the page's quick filter.

  The chip shows the facet NAME while unset and the CHOSEN VALUE once set, and turns selected, so
  an active filter is never invisible — a narrowed list that does not say why is how an operator
  ends up staring at three rows wondering where the rest went.

  Built on the vendored shadcn-vue DropdownMenu (radio group), so keyboard navigation, focus
  return, type-ahead and dismissal are the platform's rather than re-implemented here.
-->

<script setup lang="ts">
import { computed } from 'vue'
import { ChevronDown } from '@lucide/vue'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import type { FacetOption } from '@/lib/facets'

const props = defineProps<{
  // What the facet is called ("Node"), used as the trigger's accessible name.
  label: string
  // The chip's text while nothing is chosen ("All nodes"), and the menu's reset entry.
  allLabel: string
  options: readonly FacetOption[]
}>()

// '' is "no filter" — the same empty-string convention the pages already use for their query
// params, so a facet's model can be handed straight to the API layer.
const model = defineModel<string>({ required: true })

const active = computed(() => model.value !== '')

const selectedLabel = computed(
  () => props.options.find((o) => o.value === model.value)?.label ?? props.allLabel,
)
</script>

<template>
  <DropdownMenu>
    <DropdownMenuTrigger as-child>
      <button
        type="button"
        class="facet-chip"
        :class="{ 'facet-chip--active': active }"
        :aria-label="`${label}: ${selectedLabel}`"
      >
        {{ selectedLabel }}
        <ChevronDown
          :size="13"
          aria-hidden="true"
        />
      </button>
    </DropdownMenuTrigger>

    <!--
      No aria-label here: the menu takes its accessible name from the trigger via the primitive's
      own aria-labelledby, and an attribute set on this component lands on the portal wrapper
      instead of the menu, where it names nothing.
    -->
    <DropdownMenuContent
      class="facet-menu"
      align="start"
    >
      <DropdownMenuRadioGroup v-model="model">
        <DropdownMenuRadioItem value="">
          {{ allLabel }}
        </DropdownMenuRadioItem>
        <DropdownMenuRadioItem
          v-for="option in options"
          :key="option.value"
          :value="option.value"
        >
          <span class="facet-menu__label">{{ option.label }}</span>
          <span
            v-if="option.count !== undefined"
            class="facet-menu__count"
          >{{ option.count }}</span>
        </DropdownMenuRadioItem>
      </DropdownMenuRadioGroup>
    </DropdownMenuContent>
  </DropdownMenu>
</template>

<style scoped>
.facet-chip {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: 30px;
  padding: 0 var(--space-3);
  font-family: inherit;
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
  border-radius: var(--radius-full);
  border: 1px solid var(--border-default);
  background: var(--surface-2);
  color: var(--fg-muted);
  cursor: pointer;
  white-space: nowrap;
  transition:
    background var(--dur-fast) var(--ease-out),
    color var(--dur-fast) var(--ease-out),
    border-color var(--dur-fast) var(--ease-out);
}

.facet-chip:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.facet-chip--active {
  background: var(--primary-bg);
  border-color: var(--primary-border);
  color: var(--primary);
}

.facet-chip:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 0;
}

/* A facet with many values (nodes, action types) scrolls rather than running off the viewport. */
.facet-menu {
  max-width: 320px;
  max-height: 320px;
  overflow-y: auto;
}

.facet-menu__label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.facet-menu__count {
  margin-left: auto;
  padding-left: var(--space-3);
  font-family: var(--font-mono);
  font-size: var(--text-micro);
  color: var(--fg-faint);
}
</style>
