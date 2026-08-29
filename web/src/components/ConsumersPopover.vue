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
  ConsumersPopover — the "Show consumers" action from resources.md's shared Actions column.

  A popover rather than a drawer or dialog: the list is short, read-only, and its whole purpose is
  to answer "what is using this?" in place, next to the Remove button it explains. InspectDrawer is
  for full object payloads; a dialog would be a heavier interruption than the question deserves.

  The list is shown even when safety is `unknown`, where it is the best available context rather
  than a verdict — a stale list beside an explicit "this may be incomplete" is more use to an
  operator than no list at all.
-->

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Share2, Box, Layers } from '@lucide/vue'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import type { components } from '@/api/types.gen'

type ResourceConsumer = components['schemas']['ResourceConsumer']
type SafeToRemove = components['schemas']['SafeToRemove']

const props = defineProps<{
  usedBy: ResourceConsumer[]
  safeToRemove: SafeToRemove
  unknownReason?: string | null
}>()

const { t } = useI18n()

const incomplete = computed(() => props.safeToRemove === 'unknown')
</script>

<template>
  <Popover>
    <PopoverTrigger as-child>
      <button
        class="iconact"
        :aria-label="t('resources.action.showConsumers')"
        :title="t('resources.action.showConsumers')"
      >
        <Share2 :size="15" />
      </button>
    </PopoverTrigger>
    <PopoverContent
      class="consumers-pop"
      side="top"
      align="end"
    >
      <p class="consumers-pop__head">
        {{ t('resources.consumers.heading', { count: props.usedBy.length }) }}
      </p>

      <p
        v-if="incomplete"
        class="consumers-pop__warn"
      >
        {{ props.unknownReason ?? t('resources.safety.unknownFallback') }}
      </p>

      <ul
        v-if="props.usedBy.length"
        class="consumers-pop__list"
      >
        <li
          v-for="consumer in props.usedBy"
          :key="consumer.type + ':' + consumer.id"
        >
          <component
            :is="consumer.type === 'service' ? Layers : Box"
            :size="13"
            aria-hidden="true"
          />
          <span class="consumers-pop__name">{{ consumer.name || consumer.id }}</span>
          <span class="consumers-pop__type">{{
            consumer.type === 'service'
              ? t('resources.consumers.typeService')
              : t('resources.consumers.typeContainer')
          }}</span>
        </li>
      </ul>
      <p
        v-else-if="!incomplete"
        class="consumers-pop__empty"
      >
        {{ t('resources.consumers.none') }}
      </p>
    </PopoverContent>
  </Popover>
</template>

<style scoped>
.consumers-pop {
  width: 280px;
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}

.consumers-pop__head {
  margin: 0;
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
  color: var(--fg);
}

.consumers-pop__warn {
  margin: 0;
  font-size: var(--text-caption);
  color: var(--warn-fg);
}

.consumers-pop__list {
  margin: 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: var(--space-1-5);
}

.consumers-pop__list li {
  display: flex;
  align-items: center;
  gap: var(--space-1-5);
  font-size: var(--text-caption);
  color: var(--fg-muted);
}

.consumers-pop__name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.consumers-pop__type {
  margin-left: auto;
  color: var(--fg-subtle);
}

.consumers-pop__empty {
  margin: 0;
  font-size: var(--text-caption);
  color: var(--fg-subtle);
}
</style>
