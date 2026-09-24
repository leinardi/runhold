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
  -->

<!--
  RuntimePanelHost — the runtime panel's single mount, in the shell's workspace below the page. It
  shows whatever the store holds, keyed on the store's open counter so every open is a fresh body.
-->

<script setup lang="ts">
import RuntimePanel from '@/components/RuntimePanel.vue'
import ResourcePanel from '@/components/ResourcePanel.vue'
import { closeRuntimePanel, runtimePanelSeq, runtimePanelTarget } from '@/composables/useRuntimePanel'

defineProps<{
  /** The box the page and the panel share, which the panel's height is clamped against. */
  workspace: HTMLElement | null
}>()
</script>

<template>
  <RuntimePanel
    v-if="runtimePanelTarget?.kind === 'runtime'"
    :key="runtimePanelSeq"
    :target="runtimePanelTarget"
    :workspace="workspace"
    @close="closeRuntimePanel"
  />
  <ResourcePanel
    v-else-if="runtimePanelTarget?.kind === 'resource'"
    :key="runtimePanelSeq"
    :resource="runtimePanelTarget.resource"
    :tab="runtimePanelTarget.tab"
    :workspace="workspace"
    @close="closeRuntimePanel"
  />
</template>
