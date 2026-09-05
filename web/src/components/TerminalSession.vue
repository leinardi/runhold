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
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import {
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  CircleDot,
  Clock,
  Loader2,
  PowerOff,
  Square,
  TriangleAlert,
} from '@lucide/vue'
import {
  useTerminalStream,
  type TerminalAttachInfo,
  type TerminalStreamHandle,
  type TerminalStreamParams,
} from '@/composables/useTerminalStream'
import { useIsCompact } from '@/composables/useMediaQuery'
import { useSession } from '@/composables/useSession'
import { useToast } from '@/composables/useToast'
import { endTerminalSession } from '@/api/mutations'
import { errorMessage } from '@/api/errors'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import '@xterm/xterm/css/xterm.css'

const props = defineProps<{
  containerId: string
}>()

/**
 * A session outlives this component. `identity` waits for /api/me, `prompt` offers a remembered
 * session, `reconnecting` is an automatic attempt in flight, and `detached` is the manual prompt
 * after those ran out or after a code that must never be retried on its own.
 */
type SessionPhase =
  | 'identity'
  | 'prompt'
  | 'connecting'
  | 'running'
  | 'reconnecting'
  | 'detached'
  | 'exited'
  | 'shell_not_found'
  | 'error'
  | 'signInRequired'
  | 'adminRequired'

/**
 * Server error codes that mean "someone or something else decided", so retrying on our own would
 * either loop or take a session away from whoever holds it. Each shows the manual prompt instead.
 */
const MANUAL_ONLY_CODES = new Set([
  'superseded',
  'slow_client',
  'already_attached',
  'not_owner',
  'session_not_found',
  'session_starting',
  'session_ending',
  'closing',
])

/** Codes after which a remembered session ID is worthless and must not be offered again. */
const FORGET_CODES = new Set(['session_not_found', 'not_owner', 'session_ending'])

// Three attempts, doubling. Long enough to ride out a redeploy or a laptop lid; short enough that
// a session that is really gone is reported rather than retried at forever.
const RETRY_DELAYS_MS = [1000, 2000, 4000]

const STORAGE_PREFIX = 'runhold.terminal.session'

// Long enough to read, short enough that it does not read as a permanent condition — the chunk is
// gone and the terminal carried on.
const INPUT_DROPPED_NOTICE_MS = 6000

interface RememberedSession {
  sessionId: string
  attachmentId: string
}

const { t } = useI18n()
const toast = useToast()
const { user, isSessionPending, loadSession } = useSession()

const termEl = ref<HTMLDivElement | null>(null)
const phase = ref<SessionPhase>('identity')
const runningShell = ref('')
const exitCode = ref<number | null>(null)
const exitReason = ref('')
const errorText = ref('')
const customCmd = ref('')
const sessionId = ref('')
const attachmentId = ref('')
const idleTimeoutMs = ref(0)
const replayTruncated = ref(false)
const inputDropped = ref(false)
const manualCode = ref('')
const remembered = ref<RememberedSession | null>(null)
const endDialogOpen = ref(false)
const endPending = ref(false)

// The on-screen key row viewports.md asks for on a phone: "on-screen toolbar exposes Esc, Tab,
// Ctrl, arrow keys". A soft keyboard has none of them, and a shell without Esc, Tab or Ctrl-C is
// not a shell anyone can work in.
const isCompact = useIsCompact()

// Sticky, not held: there is no chord to press on a touch screen, so Ctrl arms the next key and
// then disarms itself — the modifier the operator can actually reach.
const ctrlArmed = ref(false)

let term: Terminal | null = null
let fitAddon: FitAddon | null = null
let handle: TerminalStreamHandle | null = null
let resizeObserver: ResizeObserver | null = null
let lastCols = 0
let lastRows = 0

/**
 * Every connect() takes the next generation, and every socket and timer callback carries the
 * generation and session it was created for. A callback from an older connection is discarded —
 * without it, a socket closing late would drive the state machine of the connection that replaced
 * it, and a retry timer surviving cancellation would reconnect a session the operator moved on
 * from.
 */
let generation = 0
let retryTimer: ReturnType<typeof setTimeout> | null = null
let retryAttempt = 0
let inputDroppedTimer: ReturnType<typeof setTimeout> | null = null

// Set on unmount. Without it, a handleClose already awaiting /api/me would resume after teardown,
// schedule a retry, and open a WebSocket for a destroyed component — a socket nothing closes,
// which attaches the session and blocks the next reopen until the server's read deadline.
let disposed = false

// Set by any frame that says the session is over, and by an explicit end. A close arriving
// afterwards is the socket finishing normally, not a drop worth reconnecting.
let sessionOver = false


const isLive = computed(() => phase.value === 'running')
const isDetached = computed(() => phase.value === 'detached' || phase.value === 'prompt')
const isClosed = computed(() =>
  phase.value === 'exited' || phase.value === 'error' || phase.value === 'shell_not_found',
)
const showSessionBar = computed(
  () => isLive.value || phase.value === 'reconnecting' || isDetached.value || isClosed.value,
)

const idleLabel = computed(() =>
  idleTimeoutMs.value > 0
    ? t('drawer.terminal.idleTimeout', { duration: formatDuration(idleTimeoutMs.value) })
    : t('drawer.terminal.idleDisabled'),
)

// The manual prompt names why this tab is not attached, so "resume here" is a decision rather than
// a guess. The codes are the server's, and each has its own line.
const manualMessage = computed(() => {
  switch (manualCode.value) {
    case 'superseded':
      return t('drawer.terminal.superseded')
    case 'slow_client':
      return t('drawer.terminal.slowClient')
    case 'already_attached':
      return t('drawer.terminal.alreadyAttached')
    case 'not_owner':
      return t('drawer.terminal.notOwner')
    case 'session_not_found':
      return t('drawer.terminal.sessionNotFound')
    case 'session_starting':
      return t('drawer.terminal.sessionStarting')
    case 'session_ending':
      return t('drawer.terminal.sessionEnding')
    case 'closing':
      return t('drawer.terminal.closing')
    default:
      return t('drawer.terminal.detachedPrompt')
  }
})

// An exit reason the operator can act on. Anything the server may add later falls back to the
// plain "session exited", which is still true.
const exitLabel = computed(() => {
  switch (exitReason.value) {
    case 'idle_timeout':
      return t('drawer.terminal.exitedIdle')
    case 'ended_by_operator':
      return t('drawer.terminal.exitedByOperator')
    case 'controller_shutdown':
      return t('drawer.terminal.exitedShutdown')
    case 'controller_overrun':
      return t('drawer.terminal.exitedOverrun')
    case 'start_failed':
      return t('drawer.terminal.exitedStartFailed')
    case 'agent_disconnected':
      return t('drawer.terminal.exitedAgentGone')
    case 'lifetime_exceeded':
      return t('drawer.terminal.exitedLifetime')
    default:
      return exitCode.value !== null
        ? t('drawer.terminal.exited', { code: exitCode.value })
        : t('drawer.terminal.exitedNoCode')
  }
})

// Resume is offered only when there is something to resume. After a code that means the session is
// gone, the remembered ID is worthless and re-attaching would only fail again.
const canResume = computed(
  () => !FORGET_CODES.has(manualCode.value) && (remembered.value !== null || sessionId.value !== ''),
)

const endWhatWillHappen = computed(() => [
  { kind: 'destructive' as const, text: t('drawer.terminal.endNote') },
  { kind: 'info' as const, text: t('drawer.terminal.endNoteAudit') },
])

function formatDuration(ms: number): string {
  const minutes = Math.round(ms / 60_000)
  if (minutes < 60) return `${minutes}m`

  const hours = Math.floor(minutes / 60)
  const rest = minutes % 60

  return rest === 0 ? `${hours}h` : `${hours}h${rest}m`
}

// The key is scoped to the identity as well as the container: a different operator on the same
// browser must not be offered a session they cannot attach to.
function storageKey(): string | null {
  if (!user.value) return null

  return `${STORAGE_PREFIX}:${user.value.source}:${user.value.subject}:${props.containerId}`
}

function readRemembered(): RememberedSession | null {
  const key = storageKey()
  if (!key) return null

  try {
    const raw = window.sessionStorage.getItem(key)
    if (!raw) return null

    const parsed = JSON.parse(raw) as Partial<RememberedSession>
    if (!parsed.sessionId) return null

    // An empty attachment is meaningful: the session is still there, but the attachment it was
    // last held with was taken away, so resuming has to claim it rather than reclaim it.
    return { sessionId: parsed.sessionId, attachmentId: parsed.attachmentId ?? '' }
  } catch {
    return null
  }
}

function remember(info: { sessionId: string; attachmentId: string }) {
  const key = storageKey()
  if (!key) return

  try {
    window.sessionStorage.setItem(key, JSON.stringify(info))
  } catch {
    // A browser with storage disabled loses the resume prompt, not the session.
  }
}

function forgetSession() {
  remembered.value = null

  const key = storageKey()
  if (!key) return

  try {
    window.sessionStorage.removeItem(key)
  } catch {
    // Nothing to do: the key either never existed or cannot be reached.
  }
}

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

/** Clears a pending retry without forgetting how many have been spent. */
function clearRetryTimer() {
  if (retryTimer) clearTimeout(retryTimer)
  retryTimer = null
}

/**
 * Clears the retry timer and the attempt count. Called when the session is settled one way or the
 * other — attached, ended, or replaced by an operator's own choice — never between attempts, which
 * would let the three-attempt budget refill itself and reconnect forever.
 */
function cancelRetries() {
  clearRetryTimer()
  retryAttempt = 0
}

/**
 * One connection's identity. The generation fences against a socket that has been replaced; the
 * session ID fences against a callback that belongs to a different session on the same generation,
 * which is what a retry timer firing after the operator started something else looks like.
 */
interface Connection {
  gen: number
  sessionId: string
}

function isCurrent(conn: Connection): boolean {
  return !disposed && conn.gen === generation && conn.sessionId === sessionId.value
}

function connect(params: Omit<TerminalStreamParams, 'cols' | 'rows'>, nextPhase: SessionPhase) {
  clearRetryTimer()
  handle?.close()

  generation += 1

  // An attach knows its session up front; a start learns it from the started frame, and until then
  // "" is what its callbacks are fenced against.
  const conn: Connection = { gen: generation, sessionId: params.sessionId ?? '' }

  sessionId.value = conn.sessionId
  sessionOver = false
  errorText.value = ''
  inputDropped.value = false
  phase.value = nextPhase

  if (!params.sessionId) {
    term?.reset()
    replayTruncated.value = false
  }

  handle = useTerminalStream(
    { ...params, cols: lastCols, rows: lastRows },
    {
      onStarted: (info) => {
        if (!isCurrent(conn)) return
        conn.sessionId = info.sessionId
        adoptSession(info)
      },
      onAttached: (info) => {
        if (!isCurrent(conn)) return
        conn.sessionId = info.sessionId
        adoptSession(info)
        replayTruncated.value = info.replayTruncated === true
      },
      onStdout: (data) => {
        if (!isCurrent(conn)) return
        term?.write(data)
      },
      onExit: (code, reason) => {
        if (!isCurrent(conn)) return
        handleExit(code, reason)
      },
      onError: (code, message) => {
        if (!isCurrent(conn)) return
        handleError(code, message)
      },
      onClose: () => {
        if (!isCurrent(conn)) return
        void handleClose(conn)
      },
    },
  )
}

function adoptSession(info: TerminalAttachInfo) {
  sessionId.value = info.sessionId
  attachmentId.value = info.attachmentId
  runningShell.value = info.shell
  idleTimeoutMs.value = info.idleTimeoutMs
  phase.value = 'running'

  cancelRetries()
  remember({ sessionId: info.sessionId, attachmentId: info.attachmentId })
  remembered.value = { sessionId: info.sessionId, attachmentId: info.attachmentId }

  // The size may have changed while this tab was away, and the server sizes the PTY from what the
  // attach asked for.
  if (lastCols > 0 && lastRows > 0) handle?.sendResize(lastCols, lastRows)
}

/**
 * Reasons that arrive as an exit frame but describe this attachment rather than the session. The
 * PTY is still there and can be resumed — treating them as an end would wipe the remembered
 * session and tell the operator their terminal died when someone else simply took it over.
 */
const DETACH_EXIT_REASONS = new Set(['superseded', 'slow_client'])

function handleExit(code: number | null, reason: string) {
  sessionOver = true

  cancelRetries()

  if (DETACH_EXIT_REASONS.has(reason)) {
    manualCode.value = reason
    phase.value = 'detached'

    // The session survives, so it stays remembered — but without the attachment, which the server
    // has recorded as aborted and would answer with the abort reason. A takeover resume does not
    // need it, and a fresh mount would otherwise waste its first Resume click rediscovering that.
    attachmentId.value = ''
    remember({ sessionId: sessionId.value, attachmentId: '' })
    remembered.value = { sessionId: sessionId.value, attachmentId: '' }

    return
  }

  forgetSession()

  phase.value = 'exited'
  exitCode.value = code
  exitReason.value = reason
}

function handleError(code: string, message: string) {
  // input_dropped is a notice about one chunk, not about the session: the terminal keeps running,
  // and the notice clears itself rather than sitting there for the life of the connection.
  if (code === 'input_dropped') {
    inputDropped.value = true

    if (inputDroppedTimer) clearTimeout(inputDroppedTimer)
    inputDroppedTimer = setTimeout(() => {
      inputDropped.value = false
      inputDroppedTimer = null
    }, INPUT_DROPPED_NOTICE_MS)

    return
  }

  sessionOver = true

  cancelRetries()

  if (FORGET_CODES.has(code)) forgetSession()

  if (MANUAL_ONLY_CODES.has(code)) {
    manualCode.value = code
    phase.value = 'detached'

    return
  }

  if (code === 'session_limit') {
    phase.value = 'error'
    errorText.value = t('drawer.terminal.sessionLimit')

    return
  }

  phase.value = code === 'shell_not_found' ? 'shell_not_found' : 'error'
  errorText.value = message
}

/**
 * A socket closing without a frame that explained why. If we know which session it was, the PTY is
 * still there and this is a transport problem worth retrying; otherwise the session never started
 * and the reason has to be worked out from who we are.
 */
async function handleClose(conn: Connection) {
  if (sessionOver || !isCurrent(conn)) return

  if (!sessionId.value) {
    await classifyInitialFailure(conn)

    return
  }

  if (retryAttempt >= RETRY_DELAYS_MS.length) {
    phase.value = 'detached'
    manualCode.value = ''

    return
  }

  // Revalidated before every attempt: a reconnect loop against an expired token is a loop that
  // cannot succeed, and the operator needs to be told to sign in rather than watch it spin.
  await loadSession()

  // Re-checked after the await, not only before it: the operator can end the session or close the
  // drawer while the revalidation is in flight, and a retry scheduled afterwards would reconnect a
  // session that is over.
  if (sessionOver || !isCurrent(conn)) return

  if (!user.value) {
    cancelRetries()
    phase.value = 'signInRequired'

    return
  }

  const delay = RETRY_DELAYS_MS[retryAttempt]
  const resumeSession = sessionId.value
  const resumeAttachment = attachmentId.value

  retryAttempt += 1
  phase.value = 'reconnecting'

  retryTimer = setTimeout(() => {
    // Checked again inside the timer: the operator may have ended the session, unmounted the
    // drawer, or started another one while this was pending.
    if (disposed || conn.gen !== generation || sessionId.value !== resumeSession) return

    retryTimer = null

    connect(
      { sessionId: resumeSession, previousAttachmentId: resumeAttachment },
      'reconnecting',
    )
  }, delay)
}

/**
 * Best effort. The WebSocket handshake tells a browser nothing about why it failed, so the reason
 * is inferred from an authenticated request that can answer.
 */
async function classifyInitialFailure(conn: Connection) {
  await loadSession()
  if (sessionOver || !isCurrent(conn)) return

  if (!user.value) {
    phase.value = 'signInRequired'

    return
  }

  if (user.value.role !== 'admin') {
    phase.value = 'adminRequired'

    return
  }

  phase.value = 'error'
  errorText.value = t('drawer.terminal.connectFailed')
}

function startFresh(cmd?: string) {
  cancelRetries()
  forgetSession()
  attachmentId.value = ''
  connect({ containerId: props.containerId, cmd }, 'connecting')
}

function resumeSession(takeover: boolean) {
  const target = remembered.value ?? (sessionId.value ? { sessionId: sessionId.value, attachmentId: attachmentId.value } : null)
  if (!target) {
    startFresh()

    return
  }

  // An attachment the server aborted is one it will answer with the abort reason, before it ever
  // considers the takeover. Sending it back would loop this prompt forever; omitting it is what
  // lets the takeover be decided on its merits. It is still sent for a plain reconnect, where it
  // is what identifies this client to its own attachment.
  const previousAttachmentId =
    target.attachmentId === '' || DETACH_EXIT_REASONS.has(manualCode.value)
      ? undefined
      : target.attachmentId

  retryAttempt = 0
  manualCode.value = ''

  connect(
    {
      sessionId: target.sessionId,
      previousAttachmentId,
      takeover,
    },
    'connecting',
  )
}

async function confirmEnd() {
  endDialogOpen.value = false

  if (!sessionId.value) return

  endPending.value = true

  try {
    await endTerminalSession(sessionId.value)

    // Set before anything else: the operator has ended this session, so no reconnect may follow,
    // including one whose identity revalidation is already in flight.
    sessionOver = true

    cancelRetries()
    forgetSession()

    // Settled here rather than on the server's exit frame. The 204 is the fact that justifies this
    // copy, and the frame may never arrive: a forced closure tears the writer out mid-write, which
    // is exactly the situation an operator reaches for End in. Waiting for it would leave the tab
    // showing a live session over a dead terminal.
    phase.value = 'exited'
    exitCode.value = null
    exitReason.value = 'ended_by_operator'

    toast.success(t('toast.terminalSessionEnded'), {
      actionLabel: t('common.action.viewInActivity'),
      actionTo: '/activity',
    })
  } catch (err) {
    toast.error(errorMessage(err, t('toast.terminalSessionEndFailed')))
  } finally {
    endPending.value = false
  }
}

// Everything the toolbar sends goes through the same path as a keystroke typed into the terminal:
// the session's input stream. Nothing here writes to the local screen — what appears is whatever
// the process on the other end echoes back, exactly as for a physical key.
function sendInput(data: string) {
  if (phase.value !== 'running') return

  handle?.sendInput(new TextEncoder().encode(data))
}

// The keys Ctrl means something for, matched as written rather than by arithmetic on a code point:
// uppercasing first and then measuring would treat a character that uppercases to two (German ß,
// say) as its first letter and send that letter's control code — 0x13 is XOFF, which freezes the
// terminal's output and looks like a hang.
const CONTROLLABLE_KEY = /^[a-zA-Z@[\\\]^_]$/

// The control character for a key, per the ASCII rule the terminal itself uses: Ctrl-C is 0x03
// because C is 0x43.
function controlCharacter(data: string): string | null {
  if (!CONTROLLABLE_KEY.test(data)) return null

  return String.fromCharCode(data.toUpperCase().charCodeAt(0) - 64)
}

function sendKey(data: string) {
  if (phase.value !== 'running') return

  if (!ctrlArmed.value) {
    sendInput(data)

    return
  }

  const control = controlCharacter(data)
  if (control === null) {
    // Ctrl means nothing for this key — an arrow, a paste, a character outside the control range.
    // Send it as typed and stay armed: the operator asked for a modifier and has not spent it yet,
    // and silently discarding it would leave them typing the next key unmodified without knowing.
    sendInput(data)

    return
  }

  ctrlArmed.value = false
  sendInput(control)
}

// Focus goes back to the terminal after every toolbar press, and the press itself never takes it:
// a soft keyboard closes the moment its input loses focus, and an operator who tapped Esc wants to
// keep typing.
function toolbarKey(data: string) {
  sendKey(data)
  term?.focus()
}

function toggleCtrl() {
  ctrlArmed.value = !ctrlArmed.value
  term?.focus()
}

function runCustomCommand() {
  if (!customCmd.value.trim()) return
  startFresh(customCmd.value.trim())
}

function retry() {
  startFresh()
}

/** Runs once identity is known: nothing may touch per-identity storage before then. */
function beginWithIdentity() {
  if (!user.value) {
    phase.value = 'signInRequired'

    return
  }

  remembered.value = readRemembered()

  if (remembered.value) {
    // Deliberately not an automatic attach: a remembered ID may belong to a session another tab is
    // now using, and taking it without asking is how two tabs fight over one PTY.
    sessionId.value = ''
    phase.value = 'prompt'

    return
  }

  startFresh()
}

onMounted(() => {
  term = new Terminal({ theme: buildTheme(), fontFamily: 'var(--font-mono)', cursorBlink: true })
  fitAddon = new FitAddon()
  term.loadAddon(fitAddon)
  if (termEl.value) term.open(termEl.value)
  fit()

  // Armed Ctrl applies to the next key from any source, the soft keyboard included — which is the
  // whole point: the toolbar has no letters on it.
  term.onData((data) => {
    sendKey(data)
  })

  resizeObserver = new ResizeObserver(() => fit())
  if (termEl.value) resizeObserver.observe(termEl.value)

  if (!isSessionPending.value) beginWithIdentity()
})

// The identity gate. Storage is keyed by identity, so nothing is read or written — and no socket
// is opened — until /api/me has answered.
watch(isSessionPending, (pending) => {
  if (!pending && phase.value === 'identity') beginWithIdentity()
})

onBeforeUnmount(() => {
  disposed = true

  cancelRetries()

  if (inputDroppedTimer) clearTimeout(inputDroppedTimer)
  inputDroppedTimer = null

  resizeObserver?.disconnect()
  // Closing the socket detaches; it does not end the session. The PTY keeps running on its node
  // and this tab can resume it.
  handle?.close()
  term?.dispose()
})
</script>

<template>
  <div class="term-session">
    <div
      v-if="showSessionBar"
      class="sess-bar"
    >
      <span
        v-if="isLive"
        class="sess-live"
      >
        <span
          class="sess-led"
          aria-hidden="true"
        />
        {{ t('drawer.terminal.sessionLive') }}
      </span>
      <span
        v-else-if="phase === 'reconnecting'"
        class="sess-warn"
      >
        <Loader2
          :size="13"
          class="spin"
          aria-hidden="true"
        />
        {{ t('drawer.terminal.reconnecting') }}
      </span>
      <span
        v-else-if="isDetached"
        class="sess-warn"
      >{{ t('drawer.terminal.sessionDetached') }}</span>
      <span
        v-else
        class="sess-warn"
      >{{ t('drawer.terminal.sessionClosed') }}</span>

      <span class="sess-note">
        <Clock
          :size="13"
          aria-hidden="true"
        />
        {{ idleLabel }}
      </span>

      <!-- Auditability disclosure at open (principles §7.3). It says what is recorded, and by
           omission what is not: the audit trail carries session metadata, never its contents. -->
      <span
        class="sess-note"
        :title="t('drawer.terminal.auditNoticeTitle')"
      >
        <CircleDot
          :size="13"
          aria-hidden="true"
        />
        {{ t('drawer.terminal.auditNotice') }}
      </span>

      <!-- Also offered while detached: a session nobody is attached to is exactly the one an
           operator is most likely to want ended. Hidden only when there is no session to end. -->
      <button
        v-if="!isClosed && sessionId"
        type="button"
        class="sess-end"
        :disabled="endPending"
        @click="endDialogOpen = true"
      >
        <Square
          :size="13"
          aria-hidden="true"
        />
        {{ t('drawer.terminal.endSession') }}
      </button>
    </div>

    <div
      v-if="replayTruncated"
      class="term-notice"
      role="status"
    >
      {{ t('drawer.terminal.earlierOutputDiscarded') }}
    </div>

    <div
      v-if="inputDropped"
      class="term-notice term-notice--warn"
      role="status"
    >
      {{ t('drawer.terminal.inputDropped') }}
    </div>

    <div
      ref="termEl"
      class="term-canvas"
    />

    <div
      v-if="isCompact && phase === 'running'"
      class="term-keys"
      role="group"
      :aria-label="t('drawer.terminal.keysAriaLabel')"
    >
      <button
        type="button"
        class="term-key"
        @mousedown.prevent
        @click="toolbarKey('\u001b')"
      >
        {{ t('drawer.terminal.key.esc') }}
      </button>
      <button
        type="button"
        class="term-key"
        @mousedown.prevent
        @click="toolbarKey('\t')"
      >
        {{ t('drawer.terminal.key.tab') }}
      </button>
      <button
        type="button"
        class="term-key"
        :class="{ 'term-key--armed': ctrlArmed }"
        :aria-pressed="ctrlArmed"
        @mousedown.prevent
        @click="toggleCtrl"
      >
        {{ t('drawer.terminal.key.ctrl') }}
      </button>
      <!-- The arrows are icons, with the words in each button's accessible name: the glyph is the
           key as it is printed on a keyboard, and there is nothing to translate about it. -->
      <button
        type="button"
        class="term-key"
        :aria-label="t('drawer.terminal.key.left')"
        @mousedown.prevent
        @click="toolbarKey('\u001b[D')"
      >
        <ArrowLeft
          :size="16"
          aria-hidden="true"
        />
      </button>
      <button
        type="button"
        class="term-key"
        :aria-label="t('drawer.terminal.key.down')"
        @mousedown.prevent
        @click="toolbarKey('\u001b[B')"
      >
        <ArrowDown
          :size="16"
          aria-hidden="true"
        />
      </button>
      <button
        type="button"
        class="term-key"
        :aria-label="t('drawer.terminal.key.up')"
        @mousedown.prevent
        @click="toolbarKey('\u001b[A')"
      >
        <ArrowUp
          :size="16"
          aria-hidden="true"
        />
      </button>
      <button
        type="button"
        class="term-key"
        :aria-label="t('drawer.terminal.key.right')"
        @mousedown.prevent
        @click="toolbarKey('\u001b[C')"
      >
        <ArrowRight
          :size="16"
          aria-hidden="true"
        />
      </button>
    </div>
    <div
      v-if="phase === 'identity'"
      class="term-overlay"
    >
      <Loader2
        :size="16"
        class="spin"
        aria-hidden="true"
      />
      {{ t('drawer.terminal.waitingIdentity') }}
    </div>
    <div
      v-else-if="phase === 'signInRequired'"
      class="term-overlay term-overlay--error"
    >
      <TriangleAlert
        :size="18"
        aria-hidden="true"
      />
      <span>{{ t('drawer.terminal.signInRequired') }}</span>
    </div>
    <div
      v-else-if="phase === 'adminRequired'"
      class="term-overlay term-overlay--error"
    >
      <TriangleAlert
        :size="18"
        aria-hidden="true"
      />
      <span>{{ t('drawer.terminal.adminRequired') }}</span>
    </div>
    <div
      v-else-if="phase === 'prompt'"
      class="term-overlay"
    >
      <PowerOff
        :size="18"
        aria-hidden="true"
      />
      <span>{{ t('drawer.terminal.sessionStillRunning') }}</span>
      <p class="term-detail">
        {{ t('drawer.terminal.sessionStillRunningDetail') }}
      </p>
      <div class="term-actions">
        <button
          class="term-btn"
          type="button"
          @click="resumeSession(true)"
        >
          {{ t('drawer.terminal.resume') }}
        </button>
        <button
          class="term-btn"
          type="button"
          @click="startFresh()"
        >
          {{ t('drawer.terminal.newSession') }}
        </button>
      </div>
    </div>
    <div
      v-else-if="phase === 'detached'"
      class="term-overlay"
    >
      <PowerOff
        :size="18"
        aria-hidden="true"
      />
      <span>{{ manualMessage }}</span>
      <div class="term-actions">
        <button
          v-if="canResume"
          class="term-btn"
          type="button"
          @click="resumeSession(true)"
        >
          {{ t('drawer.terminal.resumeHere') }}
        </button>
        <button
          class="term-btn"
          type="button"
          @click="startFresh()"
        >
          {{ t('drawer.terminal.newSession') }}
        </button>
      </div>
    </div>
    <div
      v-else-if="phase === 'reconnecting'"
      class="term-overlay"
    >
      <Loader2
        :size="16"
        class="spin"
        aria-hidden="true"
      />
      {{ t('drawer.terminal.reconnecting') }}
    </div>
    <div
      v-else-if="phase === 'connecting'"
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
      <span>{{ exitLabel }}</span>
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
        {{ errorText }}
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
      <span>{{ errorText || t('drawer.terminal.connectError') }}</span>
      <button
        class="term-btn"
        type="button"
        @click="retry"
      >
        {{ t('drawer.terminal.retry') }}
      </button>
    </div>
  </div>

  <ConfirmDangerDialog
    :open="endDialogOpen"
    :title="t('drawer.terminal.endTitle')"
    :description="t('drawer.terminal.endDescription')"
    :confirm-label="t('drawer.terminal.endSession')"
    :danger="true"
    :what-will-happen="endWhatWillHappen"
    @confirm="confirmEnd"
    @cancel="endDialogOpen = false"
  />
</template>


<style scoped>
.term-keys {
  display: flex;
  gap: var(--space-1-5);
  padding: var(--space-2) var(--space-2-5);
  padding-bottom: calc(var(--space-2) + env(safe-area-inset-bottom, 0px));
  border-top: 1px solid var(--border-subtle);
  background: var(--surface-2);
  overflow-x: auto;
}

.term-key {
  flex: 1 0 auto;
  min-width: 44px;
  min-height: 44px;
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  background: var(--surface-1);
  color: var(--fg);
  font-family: var(--font-mono);
  font-size: var(--text-sm);
}

/* Armed Ctrl has to be visible: the operator is holding a modifier they cannot feel. */
.term-key--armed {
  background: var(--primary);
  border-color: var(--primary);
  color: var(--primary-fg);
}

.term-key:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 2px;
}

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

/* Session bar — mirrors the console UI kit's .sess-bar contract. */
.sess-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--space-2-5);
  padding: var(--space-2) var(--space-3-5);
  border-bottom: 1px solid var(--border-subtle);
  background: var(--surface-1);
  color: var(--fg-subtle);
  font-size: var(--text-caption);
}

.sess-live {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  color: var(--ok-fg);
}

.sess-led {
  width: var(--space-1-5);
  height: var(--space-1-5);
  border-radius: 50%;
  background: var(--ok);
}

.sess-warn {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  color: var(--warn-fg);
}

.sess-note {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  color: var(--fg-faint);
}

.sess-end {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  margin-left: auto;
  height: 28px;
  padding: 0 var(--space-2-5);
  border: 1px solid var(--danger-border);
  border-radius: var(--radius-sm);
  background: var(--danger-bg);
  color: var(--danger);
  cursor: pointer;
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
}

.sess-end:hover:not(:disabled) {
  background: color-mix(in oklch, var(--danger) 16%, transparent);
}

.sess-end:disabled {
  cursor: not-allowed;
  opacity: 0.5;
}

.sess-end:focus-visible {
  outline: var(--space-0-5) solid var(--ring);
  outline-offset: var(--space-0-5);
}

.term-notice {
  padding: var(--space-1-5) var(--space-3-5);
  border-bottom: 1px solid var(--border-subtle);
  background: var(--surface-2);
  color: var(--fg-muted);
  font-size: var(--text-caption);
}

.term-notice--warn {
  color: var(--warn-fg);
}

.term-actions {
  display: flex;
  gap: var(--space-2);
}
</style>
