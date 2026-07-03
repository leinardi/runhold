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
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { Loader2, PowerOff, TriangleAlert } from '@lucide/vue'
import { useTerminalStream, type TerminalStreamHandle } from '@/composables/useTerminalStream'
import '@xterm/xterm/css/xterm.css'

const props = defineProps<{
  containerId: string
}>()

type SessionPhase = 'connecting' | 'running' | 'exited' | 'shell_not_found' | 'error'

const { t } = useI18n()

const termEl = ref<HTMLDivElement | null>(null)
const phase = ref<SessionPhase>('connecting')
const runningShell = ref('')
const exitCode = ref<number | null>(null)
const exitReason = ref('')
const errorMessage = ref('')
const customCmd = ref('')

let term: Terminal | null = null
let fitAddon: FitAddon | null = null
let handle: TerminalStreamHandle | null = null
let resizeObserver: ResizeObserver | null = null
let lastCols = 0
let lastRows = 0

function cssVar(name: string): string {
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim()
}

function buildTheme() {
  return {
    background: cssVar('--term-bg'),
    foreground: cssVar('--term-fg'),
    cursor: cssVar('--primary'),
    selectionBackground: cssVar('--border-default'),
  }
}

function fit() {
  if (!term || !fitAddon) return
  fitAddon.fit()
  if (term.cols !== lastCols || term.rows !== lastRows) {
    lastCols = term.cols
    lastRows = term.rows
    if (phase.value === 'running') handle?.sendResize(lastCols, lastRows)
  }
}

function connect(cmd?: string) {
  handle?.close()
  phase.value = 'connecting'
  errorMessage.value = ''
  term?.reset()

  handle = useTerminalStream(
    { containerId: props.containerId, cols: lastCols, rows: lastRows, cmd },
    {
      onStarted: (shell) => {
        phase.value = 'running'
        runningShell.value = shell
      },
      onStdout: (data) => term?.write(data),
      onExit: (code, reason) => {
        phase.value = 'exited'
        exitCode.value = code
        exitReason.value = reason
      },
      onError: (code, message) => {
        phase.value = code === 'shell_not_found' ? 'shell_not_found' : 'error'
        errorMessage.value = message
      },
      onClose: () => {
        if (phase.value === 'connecting' || phase.value === 'running') {
          phase.value = 'error'
          errorMessage.value = t('drawer.terminal.connectionLost')
        }
      },
    },
  )
}

function runCustomCommand() {
  if (!customCmd.value.trim()) return
  connect(customCmd.value.trim())
}

function retry() {
  connect()
}

onMounted(() => {
  term = new Terminal({ theme: buildTheme(), fontFamily: 'var(--font-mono)', cursorBlink: true })
  fitAddon = new FitAddon()
  term.loadAddon(fitAddon)
  if (termEl.value) term.open(termEl.value)
  fit()

  term.onData((data) => {
    if (phase.value === 'running') handle?.sendInput(new TextEncoder().encode(data))
  })

  resizeObserver = new ResizeObserver(() => fit())
  if (termEl.value) resizeObserver.observe(termEl.value)

  connect()
})

onBeforeUnmount(() => {
  resizeObserver?.disconnect()
  handle?.close()
  term?.dispose()
})
</script>

<template>
  <div class="term-session">
    <div
      ref="termEl"
      class="term-canvas"
    />
    <div
      v-if="phase === 'connecting'"
      class="term-overlay"
    >
      <Loader2
        :size="16"
        class="spin"
        aria-hidden="true"
      />
      {{ t('drawer.terminal.connecting') }}
    </div>
    <div
      v-else-if="phase === 'running'"
      class="term-status"
    >
      {{ t('drawer.terminal.runningAs', { shell: runningShell }) }}
    </div>
    <div
      v-else-if="phase === 'exited'"
      class="term-overlay"
    >
      <PowerOff
        :size="18"
        aria-hidden="true"
      />
      <span>{{ exitCode !== null ? t('drawer.terminal.exited', { code: exitCode }) : t('drawer.terminal.exitedNoCode') }}</span>
      <button
        class="term-btn"
        type="button"
        @click="retry"
      >
        {{ t('drawer.terminal.newSession') }}
      </button>
    </div>
    <div
      v-else-if="phase === 'shell_not_found'"
      class="term-overlay term-overlay--error"
    >
      <TriangleAlert
        :size="18"
        aria-hidden="true"
      />
      <span>{{ t('drawer.terminal.shellNotFound') }}</span>
      <p class="term-detail">
        {{ errorMessage }}
      </p>
      <label class="term-cmd">
        <span>{{ t('drawer.terminal.customCommandLabel') }}</span>
        <input
          v-model="customCmd"
          type="text"
          :placeholder="t('drawer.terminal.customCommandPlaceholder')"
          @keydown.enter="runCustomCommand"
        >
      </label>
      <button
        class="term-btn"
        type="button"
        :disabled="!customCmd.trim()"
        @click="runCustomCommand"
      >
        {{ t('drawer.terminal.runCommand') }}
      </button>
    </div>
    <div
      v-else-if="phase === 'error'"
      class="term-overlay term-overlay--error"
    >
      <TriangleAlert
        :size="18"
        aria-hidden="true"
      />
      <span>{{ errorMessage || t('drawer.terminal.connectError') }}</span>
      <button
        class="term-btn"
        type="button"
        @click="retry"
      >
        {{ t('drawer.terminal.retry') }}
      </button>
    </div>
  </div>
</template>

<style scoped>
.term-session {
  position: relative;
  min-height: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  background: var(--term-bg);
}

.term-canvas {
  min-height: 0;
  flex: 1;
  padding: var(--space-3-5) var(--space-4);
}

.term-status {
  position: absolute;
  top: var(--space-2);
  right: var(--space-3);
  padding: var(--space-0-5) var(--space-2);
  border-radius: var(--radius-md);
  background: color-mix(in oklch, var(--surface-1) 80%, transparent);
  color: var(--fg-faint);
  font-family: var(--font-mono);
  font-size: var(--text-nano);
}

.term-overlay {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: var(--space-2-5);
  padding: var(--space-6);
  background: var(--term-bg);
  color: var(--term-fg);
  font-family: var(--font-mono);
  font-size: var(--text-sm);
  text-align: center;
}

.term-overlay--error {
  color: var(--danger);
}

.term-detail {
  max-width: 60ch;
  margin: 0;
  color: var(--fg-faint);
  font-size: var(--text-caption);
}

.term-cmd {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--space-1-5);
  color: var(--fg-muted);
  font-size: var(--text-caption);
}

.term-cmd input {
  width: 260px;
  height: 32px;
  padding: 0 var(--space-2-5);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  background: var(--surface-2);
  color: var(--fg);
  font-family: var(--font-mono);
  font-size: var(--text-sm);
}

.term-cmd input:focus-visible {
  outline: var(--space-0-5) solid var(--ring);
  outline-offset: var(--space-0-5);
}

.term-btn {
  height: 30px;
  padding: 0 var(--space-3);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  background: var(--surface-2);
  color: var(--fg);
  cursor: pointer;
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
}

.term-btn:hover:not(:disabled) {
  background: var(--surface-3);
}

.term-btn:disabled {
  cursor: not-allowed;
  opacity: 0.5;
}

.term-btn:focus-visible {
  outline: var(--space-0-5) solid var(--ring);
  outline-offset: var(--space-0-5);
}

.spin {
  animation: term-spin 1s linear infinite;
}

@keyframes term-spin {
  to {
    transform: rotate(360deg);
  }
}
</style>
