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
import { computed, nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Terminal } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import type { TerminalShellProbe } from '@/composables/useTerminalStream'
import { joinNames, withAside } from '@/lib/punctuation'

/**
 * The session bar's shell cluster: what the agent attached and how it got there, and the explicit
 * way to run something else. A read-out, not a picker — the shell is resolved by probing the
 * policy candidates in order, and overriding it starts a new session rather than swapping the
 * command under the live one.
 */
const props = defineProps<{
  shell: string
  tried?: TerminalShellProbe[]
  custom: boolean
  /**
   * Ends whatever is attached and starts a new session with cmd, or with the probed shells when cmd
   * is undefined. Resolves false when the old session could not be ended: nothing was replaced, so
   * the override row stays open with its draft.
   */
  attach: (cmd: string | undefined) => Promise<boolean>
  /** Something else is already ending the session, such as a confirmed End session. */
  busy?: boolean
}>()

const { t } = useI18n()

const editing = ref(false)
const draft = ref('')
const pending = ref(false)
const locked = computed(() => pending.value || props.busy === true)
const inputEl = ref<HTMLInputElement | null>(null)

const probeTitle = computed(() => {
  const how = props.custom ? t('drawer.terminal.custom') : t('drawer.terminal.autoDetected')
  if (!props.tried?.length) return withAside(props.shell, how)

  const probes = joinNames(props.tried.map((probe) =>
    withAside(probe.path, probe.found ? t('drawer.terminal.probeFound') : t('drawer.terminal.probeNotFound'))))

  return t('drawer.terminal.probedTooltip', { probes })
})

async function openOverride() {
  draft.value = props.shell
  editing.value = true
  await nextTick()
  inputEl.value?.focus()
}

async function run(cmd: string | undefined) {
  if (locked.value) return

  pending.value = true
  try {
    if (await props.attach(cmd)) {
      editing.value = false
      draft.value = ''
    }
  } finally {
    pending.value = false
  }
}

function submit() {
  const cmd = draft.value.trim()
  if (cmd) void run(cmd)
}
</script>

<template>
  <span
    class="sess-shell"
    :title="probeTitle"
  >
    <span class="faint">{{ t('drawer.terminal.shellLabel') }}</span>
    <span class="path">{{ shell }}</span>
    <span
      class="how"
      :class="{ custom }"
    >{{ custom ? t('drawer.terminal.custom') : t('drawer.terminal.autoDetected') }}</span>
  </span>
  <Button
    variant="ghost"
    size="sm"
    :disabled="editing || locked"
    @click="openOverride"
  >
    <Terminal
      :size="13"
      aria-hidden="true"
    />
    {{ custom ? t('drawer.terminal.changeCommand') : t('drawer.terminal.override') }}
  </Button>
  <!-- Offered on every custom session, whether or not a found shell is known: a custom start is
       never probed and a resume does not carry a trace, and restarting with no command makes the
       agent probe again from scratch anyway. -->
  <Button
    v-if="custom"
    variant="ghost"
    size="sm"
    :disabled="locked"
    @click="run(undefined)"
  >
    {{ t('drawer.terminal.useAutoDetected') }}
  </Button>
  <form
    v-if="editing"
    class="sess-override"
    @submit.prevent="submit"
  >
    <label
      for="sess-cmd"
      class="faint"
    >{{ t('drawer.terminal.customCommandLabel') }}</label>
    <input
      id="sess-cmd"
      ref="inputEl"
      v-model="draft"
      type="text"
      spellcheck="false"
      autocomplete="off"
      :placeholder="t('drawer.terminal.customCommandPlaceholder')"
    >
    <Button
      type="submit"
      size="sm"
      :disabled="!draft.trim() || locked"
    >
      {{ t('drawer.terminal.attach') }}
    </Button>
    <Button
      type="button"
      variant="ghost"
      size="sm"
      :disabled="locked"
      @click="editing = false"
    >
      {{ t('dialogs.confirm.cancel') }}
    </Button>
    <span class="hint">{{ t('drawer.terminal.overrideHint', { shell }) }}</span>
  </form>
</template>

<style scoped>
.faint {
  color: var(--fg-faint);
}

.sess-shell {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
}

.sess-shell .path {
  color: var(--fg);
  font-family: var(--font-mono);
  font-size: var(--text-caption);
}

.sess-shell .how {
  padding: var(--space-0-5) var(--space-1-5);
  border-radius: var(--radius-sm);
  background: var(--surface-3);
  color: var(--fg-faint);
  font-size: var(--text-nano);
  letter-spacing: var(--tracking-caps-tight);
  text-transform: uppercase;
}

.sess-shell .how.custom {
  background: var(--primary-bg);
  color: var(--primary);
}

/* The row wraps below the whole session bar: it is the last flex item and takes the full line,
   bleeding out to the bar's edges so it reads as its own strip. */
.sess-override {
  order: 1;
  display: flex;
  flex-basis: 100%;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-2);
  margin: 0 calc(-1 * var(--space-3-5)) calc(-1 * var(--space-2));
  padding: var(--space-2-5) var(--space-3-5);
  border-top: 1px solid var(--border-subtle);
  background: var(--surface-2);
  color: var(--fg-subtle);
  font-size: var(--text-caption);
}

.sess-override input {
  flex: 1;
  min-width: 0;
  height: calc(var(--space-6) + var(--space-1));
  padding: 0 var(--space-2);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-sm);
  background: var(--surface-1);
  color: var(--fg);
  font-family: var(--font-mono);
  font-size: var(--text-caption);
}

.sess-override input:focus-visible {
  border-color: var(--primary);
  outline: var(--space-0-5) solid var(--ring);
  outline-offset: 0;
}

.sess-override .hint {
  flex-basis: 100%;
  color: var(--fg-faint);
  font-size: var(--text-micro);
  line-height: var(--lh-normal);
}
</style>
