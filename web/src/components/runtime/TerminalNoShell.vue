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
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { CircleX } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import type { TerminalShellProbe } from '@/composables/useTerminalStream'

/**
 * The recovery state when no shell candidate could be started. It shows the evidence — every
 * candidate the agent probed, in order — rather than only the verdict, and offers a custom command,
 * which is how a session is recovered in a shell-less image.
 */
defineProps<{
  /** The probe trace; absent from an agent too old to report it, when message stands in. */
  tried?: TerminalShellProbe[]
  message: string
}>()

const emit = defineEmits<{ attach: [cmd: string] }>()

const { t } = useI18n()

const draft = ref('')

function submit() {
  const cmd = draft.value.trim()
  if (cmd) emit('attach', cmd)
}
</script>

<template>
  <div class="no-shell">
    <div class="ns-glyph">
      <CircleX
        :size="20"
        aria-hidden="true"
      />
    </div>
    <div class="ns-title">
      {{ t('drawer.terminal.shellNotFound') }}
    </div>
    <p class="ns-body">
      {{ t('drawer.terminal.noShellBody') }}
    </p>
    <ul
      v-if="tried?.length"
      class="probe-list"
    >
      <li
        v-for="probe in tried"
        :key="probe.path"
      >
        <span class="p">{{ probe.path }}</span>
        <span class="r">{{ t('drawer.terminal.probeNotFound') }}</span>
      </li>
    </ul>
    <p
      v-else
      class="ns-message"
    >
      {{ message }}
    </p>
    <form
      class="sess-recover"
      @submit.prevent="submit"
    >
      <label
        for="sess-cmd-recover"
        class="faint"
      >{{ t('drawer.terminal.customCommandLabel') }}</label>
      <div class="row">
        <input
          id="sess-cmd-recover"
          v-model="draft"
          type="text"
          spellcheck="false"
          autocomplete="off"
          :placeholder="t('drawer.terminal.customCommandPlaceholder')"
        >
        <Button
          type="submit"
          size="sm"
          :disabled="!draft.trim()"
        >
          {{ t('drawer.terminal.attach') }}
        </Button>
      </div>
      <span class="hint">{{ t('drawer.terminal.recoverHint') }}</span>
    </form>
  </div>
</template>

<style scoped>
.no-shell {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  /* Safe, because a short panel overflows this: plain centering would push the top above the scroll
     origin, where no scrolling reaches it. */
  justify-content: safe center;
  gap: var(--space-2);
  padding: var(--space-8) var(--space-6);
  overflow-y: auto;
  /* A theme-following surface, not the terminal's own always-dark ground: this is page copy, and
     --fg and its muted steps are dark in the light theme. */
  background: var(--surface-1);
  color: var(--fg);
  text-align: center;
}

/* Rigid, so a short panel scrolls the column instead of squashing the fixed-height glyph. */
.no-shell > * {
  flex: none;
  width: 100%;
  max-width: 60ch;
}

.ns-glyph {
  display: grid;
  width: var(--space-10);
  height: var(--space-10);
  place-items: center;
  border: 1px solid var(--danger-border);
  border-radius: var(--radius-lg);
  background: var(--danger-bg);
  color: var(--danger-fg);
}

.ns-title {
  font-size: var(--text-md);
  font-weight: var(--weight-semibold);
}

.ns-body,
.ns-message {
  margin: 0;
  color: var(--fg-muted);
  font-size: var(--text-caption);
  line-height: var(--lh-normal);
}

.ns-message {
  font-family: var(--font-mono);
}

.faint {
  color: var(--fg-faint);
}

/* Every candidate that was tried, in order, with its result: operators need the evidence, not just
   the verdict. */
.probe-list {
  margin: var(--space-3) 0 0;
  padding: 0;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  background: var(--surface-2);
  list-style: none;
  text-align: left;
}

.probe-list li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-3);
  padding: var(--space-1-5) var(--space-2-5);
  border-top: 1px solid var(--border-subtle);
  font-family: var(--font-mono);
  font-size: var(--text-micro);
}

.probe-list li:first-child {
  border-top: none;
}

.probe-list .p {
  color: var(--fg-muted);
}

.probe-list .r {
  color: var(--danger-fg);
}

.sess-recover {
  display: block;
  margin-top: var(--space-4);
  font-size: var(--text-caption);
  text-align: left;
}

.sess-recover .row {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  margin-top: var(--space-1-5);
}

.sess-recover input {
  flex: 1;
  min-width: 0;
  height: calc(var(--space-6) + var(--space-1));
  padding: 0 var(--space-2);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-sm);
  background: var(--surface-2);
  color: var(--fg);
  font-family: var(--font-mono);
  font-size: var(--text-caption);
}

.sess-recover input:focus-visible {
  border-color: var(--primary);
  outline: var(--space-0-5) solid var(--ring);
  outline-offset: 0;
}

.sess-recover .hint {
  display: block;
  margin-top: var(--space-2);
  color: var(--fg-faint);
  font-size: var(--text-micro);
  line-height: var(--lh-normal);
}
</style>
