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
  SafeToRemoveCell — the consumer-safety answer for one resource.

  Four states. Not removable comes first and wins over the rest: Runhold does not support removing
  this object at all (a predefined or Swarm-managed network, say), so whether anything uses it is
  beside the point, and calling it safe would offer an action the server refuses. The other three
  are the consumer answer. The console prototype had only safe/in-use, but consumer inventory can
  fail to establish either: stale, incomplete, offline or degraded agent inventory reports
  `unknown`, never `safe` (docs/features/ui/resources.md, docs/features/data-model.md). Rendering
  that as "in use" would understate it and rendering it as "safe" would be exactly the falsely-safe
  answer the whole model exists to prevent, so it gets its own visible state carrying the reason.

  Not ConditionBadge or StatusBadge: those are fixed enums over workload conditions and runtime
  status respectively, and neither expresses a tri-state removal-safety answer with an attached
  explanation.
-->

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, Lock, CircleHelp } from '@lucide/vue'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { useLongPress } from '@/composables/useLongPress'
import type { components } from '@/api/types.gen'

type SafeToRemove = components['schemas']['SafeToRemove']

// removalEligible defaults to true explicitly: Vue reads an absent boolean prop as false, which would
// mark every caller that has no removal answer to give as not removable.
const props = withDefaults(defineProps<{
  safeToRemove: SafeToRemove
  /** Present only when safeToRemove is 'unknown'; explains what evidence was missing. */
  unknownReason?: string | null
  /** False when Runhold does not support removing this object at all; absent means it does. */
  removalEligible?: boolean
  /** The server's reason removal is unsupported, present when removalEligible is false. */
  removalBlockedReason?: string | null
}>(), { unknownReason: null, removalEligible: true, removalBlockedReason: null })

const { t } = useI18n()

const notRemovable = computed(() => props.removalEligible === false)

const view = computed(() => {
  if (notRemovable.value) return { cls: 'no', icon: Lock, label: t('resources.safety.notRemovable') }

  switch (props.safeToRemove) {
    case 'safe':
      return { cls: 'yes', icon: Check, label: t('resources.safety.safe') }
    case 'in-use':
      return { cls: 'no', icon: Lock, label: t('resources.safety.inUse') }
    default:
      return { cls: 'unknown', icon: CircleHelp, label: t('resources.safety.unknown') }
  }
})

// Not removable and unknown carry an explanation, and the backend owns its wording — the UI renders
// it and never re-derives it.
const reason = computed(() => {
  if (notRemovable.value) return props.removalBlockedReason ?? t('resources.action.removeNotYetAvailable')

  return props.safeToRemove === 'unknown' ? (props.unknownReason ?? t('resources.safety.unknownFallback')) : ''
})

// The reason this pill gives is the whole answer to "why can I not remove this", and on a phone
// there is no hover to ask with. Long-press is the substitute viewports.md names.
const tipOpen = ref(false)
const longPress = useLongPress(() => { tipOpen.value = true })
</script>

<template>
  <!-- disable-closing-trigger: Reka closes a tooltip on a click of its trigger, and the click that
       follows a long press would shut the tooltip the press just opened. Nothing is lost on a
       pointer that has hover — it still closes when the cursor leaves. -->
  <TooltipProvider
    v-if="reason"
    :delay-duration="150"
    :disable-closing-trigger="true"
  >
    <Tooltip v-model:open="tipOpen">
      <TooltipTrigger as-child>
        <span
          class="safe"
          :class="view.cls"
          tabindex="0"
          v-on="longPress.handlers"
        >
          <component
            :is="view.icon"
            :size="13"
          />
          {{ view.label }}
        </span>
      </TooltipTrigger>
      <TooltipContent side="top">
        {{ reason }}
      </TooltipContent>
    </Tooltip>
  </TooltipProvider>
  <span
    v-else
    class="safe"
    :class="view.cls"
  >
    <component
      :is="view.icon"
      :size="13"
    />
    {{ view.label }}
  </span>
</template>

<!--
  No scoped styles: `.safe` is global in web/src/styles/badges.css, because the volumes Protected
  chip renders the same vocabulary from a different component and a scoped block cannot reach it.
-->
