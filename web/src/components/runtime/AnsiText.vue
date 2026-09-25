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

<script setup lang="ts">
import { computed } from 'vue'
import { ansiSegments } from '@/lib/ansi'

/**
 * One log line with its ANSI colour and style shown. The text is interpolated, never parsed as
 * markup: log output is untrusted.
 */
const props = defineProps<{ text: string }>()

const segments = computed(() => ansiSegments(props.text))
</script>

<template>
  <span
    v-for="(segment, index) in segments"
    :key="index"
    :class="['ansi', ...segment.classes]"
  >{{ segment.text }}</span>
</template>

<style scoped>
/* Colours go through --ansi-fg and --ansi-bg rather than straight to color and background, so dim
   can fade whichever foreground is in effect: currentColor would be the inherited colour, and
   throw an explicit ANSI one away. */
.ansi {
  color: var(--ansi-fg, inherit);
  background: var(--ansi-bg, transparent);
}

.ansi-fg-black { --ansi-fg: var(--ansi-black); }
.ansi-fg-red { --ansi-fg: var(--ansi-red); }
.ansi-fg-green { --ansi-fg: var(--ansi-green); }
.ansi-fg-yellow { --ansi-fg: var(--ansi-yellow); }
.ansi-fg-blue { --ansi-fg: var(--ansi-blue); }
.ansi-fg-magenta { --ansi-fg: var(--ansi-magenta); }
.ansi-fg-cyan { --ansi-fg: var(--ansi-cyan); }
.ansi-fg-white { --ansi-fg: var(--ansi-white); }
.ansi-fg-bright-black { --ansi-fg: var(--ansi-bright-black); }
.ansi-fg-bright-red { --ansi-fg: var(--ansi-bright-red); }
.ansi-fg-bright-green { --ansi-fg: var(--ansi-bright-green); }
.ansi-fg-bright-yellow { --ansi-fg: var(--ansi-bright-yellow); }
.ansi-fg-bright-blue { --ansi-fg: var(--ansi-bright-blue); }
.ansi-fg-bright-magenta { --ansi-fg: var(--ansi-bright-magenta); }
.ansi-fg-bright-cyan { --ansi-fg: var(--ansi-bright-cyan); }
.ansi-fg-bright-white { --ansi-fg: var(--ansi-bright-white); }
/* Reverse with no background set: the text takes the log surface's own colour. */
.ansi-fg-default-bg { --ansi-fg: var(--term-bg); }

.ansi-bg-black { --ansi-bg: var(--ansi-black); }
.ansi-bg-red { --ansi-bg: var(--ansi-red); }
.ansi-bg-green { --ansi-bg: var(--ansi-green); }
.ansi-bg-yellow { --ansi-bg: var(--ansi-yellow); }
.ansi-bg-blue { --ansi-bg: var(--ansi-blue); }
.ansi-bg-magenta { --ansi-bg: var(--ansi-magenta); }
.ansi-bg-cyan { --ansi-bg: var(--ansi-cyan); }
.ansi-bg-white { --ansi-bg: var(--ansi-white); }
.ansi-bg-bright-black { --ansi-bg: var(--ansi-bright-black); }
.ansi-bg-bright-red { --ansi-bg: var(--ansi-bright-red); }
.ansi-bg-bright-green { --ansi-bg: var(--ansi-bright-green); }
.ansi-bg-bright-yellow { --ansi-bg: var(--ansi-bright-yellow); }
.ansi-bg-bright-blue { --ansi-bg: var(--ansi-bright-blue); }
.ansi-bg-bright-magenta { --ansi-bg: var(--ansi-bright-magenta); }
.ansi-bg-bright-cyan { --ansi-bg: var(--ansi-bright-cyan); }
.ansi-bg-bright-white { --ansi-bg: var(--ansi-bright-white); }
/* Reverse with no foreground set: the background takes the log text's own colour. */
.ansi-bg-default-fg { --ansi-bg: var(--term-fg); }

.ansi-bold { font-weight: var(--weight-bold); }
.ansi-dim { color: color-mix(in oklch, var(--ansi-fg, var(--term-fg)) 60%, transparent); }
.ansi-italic { font-style: italic; }

/* One class per combination: separate classes would each set text-decoration-line and overwrite
   one another. */
.ansi-deco-underline { text-decoration-line: underline; }
.ansi-deco-strike { text-decoration-line: line-through; }
.ansi-deco-overline { text-decoration-line: overline; }
.ansi-deco-underline-strike { text-decoration-line: underline line-through; }
.ansi-deco-underline-overline { text-decoration-line: underline overline; }
.ansi-deco-strike-overline { text-decoration-line: line-through overline; }
.ansi-deco-underline-strike-overline { text-decoration-line: underline line-through overline; }
</style>
