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

<script setup lang="ts">
import {
  computed,
  onMounted,
  onUnmounted,
  ref,
  useTemplateRef,
  watch,
  type ComponentPublicInstance,
} from 'vue'
import { useI18n } from 'vue-i18n'
import {
  FileJson,
  Maximize2,
  Minimize2,
  ScrollText,
  SquareTerminal,
  X,
} from '@lucide/vue'
import {
  DialogContent,
  DialogOverlay,
  DialogPortal,
  DialogRoot,
  DialogTitle,
} from 'reka-ui'
import { useShortcutContext, type ShortcutEntityType } from '@/composables/useShortcutContext'
import { containerActions, workloadActions } from '@/actions/actionDefs'
import { inspectContainer } from '@/api/containers'
import { inspectService } from '@/api/services'
import { inspectNode } from '@/api/nodes'
import { getTask } from '@/api/tasks'
import {
  renewLogStream,
  startAgentLogs,
  startContainerLogs,
  startServiceLogs,
  stopLogStream,
  type LogLine,
  type LogsStartOptions,
} from '@/api/logs'
import { subscribeLogStream, type LogEndInfo } from '@/api/logEvents'
import { ApiError } from '@/api/errors'
import { agentServesOwnLogs } from '@/composables/useAgentReachability'
import { listTasks } from '@/api/tasks'
import InspectTab from '@/components/runtime/InspectTab.vue'
import LogsTab from '@/components/runtime/LogsTab.vue'
import TerminalTab from '@/components/runtime/TerminalTab.vue'
import { resolvePreset, type DateRangeValue } from '@/lib/pickers'
import { useJsonInspect } from '@/composables/useJsonInspect'
import type { RuntimeTab } from '@/composables/useRuntimeDrawerTarget'

type RuntimeTargetType = 'service' | 'container' | 'node' | 'task'

const props = withDefaults(defineProps<{
  open: boolean
  targetType: RuntimeTargetType
  targetId: string
  title: string
  subtitle?: string | null
  initialTab?: RuntimeTab
  // A node drawer's logs are its agent's own: the agent bound to the node, and whether it is
  // reachable. Unused for other targets.
  agentId?: string | null
  agentStatus?: string | null
}>(), {
  initialTab: 'inspect',
  subtitle: null,
  agentId: null,
  agentStatus: null,
})

const emit = defineEmits<{
  close: []
}>()

// Settled below, once the tabs this target has are known.
const activeTab = ref<RuntimeTab>('inspect')
const fullScreen = ref(false)
const inspectData = ref<Record<string, unknown> | null>(null)
const prevInspectData = ref<Record<string, unknown> | null>(null)
const inspectError = ref<string | null>(null)
const inspectLoading = ref(false)
const inspectView = ref<'pretty' | 'raw' | 'diff'>('pretty')
const copied = ref(false)
const logsLive = ref(true)
const { t } = useI18n()

const logsRangeLabel = ref(t('drawer.range.preset15m'))
const logsRange = ref<DateRangeValue | null>(null)
// True once the user has explicitly changed the range via RangePicker. Until then,
// each stream start re-seeds a fresh "last 15 minutes" window from RangePicker's own
// default-preset="15m", so the displayed label always matches what was requested.
const logsRangeUserSet = ref(false)
const logsLineCap = ref('1000')
const logsShowTimestamps = ref(true)
const logsWrap = ref(false)
const logsSearch = ref('')
const logsLines = ref<LogLine[]>([])
const logsLoading = ref(false)
const logsError = ref<string | null>(null)
const logsEnded = ref(false)
const logsEndCode = ref<string | null>(null)
const logsEndMessage = ref<string | null>(null)
const logsEndReason = ref<string | null>(null)

interface TerminalTaskOption {
  containerId: string
  label: string
}

const terminalContainers = ref<TerminalTaskOption[]>([])
const terminalContainerId = ref<string | null>(null)
const terminalTasksLoading = ref(false)
const terminalTasksError = ref<string | null>(null)

let inspectRequest = 0
let logsRequest = 0
let terminalTasksRequest = 0
let activeStreamId: string | null = null
let unsubscribeLogs: (() => void) | null = null
let renewTimer: ReturnType<typeof setInterval> | null = null

// An agent-logs stream is leased for 90 seconds by the controller; renewing well inside that keeps
// an open view's slot through a missed beat or two.
const AGENT_STREAM_RENEW_MS = 30_000
let copyTimer: ReturnType<typeof setTimeout> | null = null

const tabIcon = computed(() => {
  if (activeTab.value === 'logs') return ScrollText
  if (activeTab.value === 'terminal') return SquareTerminal
  return FileJson
})

const inspectText = computed(() => {
  if (!inspectData.value) return ''
  return inspectView.value !== 'raw' ? JSON.stringify(inspectData.value, null, 2) : JSON.stringify(inspectData.value)
})

const { hasDiff, diffLines } = useJsonInspect(prevInspectData, inspectData)

const visibleLogLines = computed(() => {
  if (logsLineCap.value === 'all') return logsLines.value
  const cap = Number(logsLineCap.value)
  return Number.isFinite(cap) ? logsLines.value.slice(-cap) : logsLines.value
})

const filteredLogLines = computed(() => {
  const query = logsSearch.value.trim().toLowerCase()
  if (!query) return visibleLogLines.value
  return visibleLogLines.value.filter((line) => formatLogLine(line).toLowerCase().includes(query))
})

const logsCapLabel = computed(() => (
  logsLineCap.value === 'all'
    ? t('drawer.logs.capAll')
    : t('drawer.logs.capLines', { count: logsLineCap.value })
))

// A node's logs are its agent's own output: no time window to show, only how many lines were asked
// for.
const logsStreamHeader = computed(() => (
  isNodeTarget.value
    ? t('drawer.logs.agentStreamHeader', { targetId: props.title, cap: logsCapLabel.value })
    : t('drawer.logs.streamHeader', { targetId: props.targetId, range: logsRangeLabel.value, cap: logsCapLabel.value })
))

const logsTruncatedNote = computed(() => (
  isNodeTarget.value
    ? t('drawer.logs.agentTruncatedNote', { cap: logsCapLabel.value })
    : t('drawer.logs.truncatedNote', { cap: logsCapLabel.value })
))

// True when the engine may hold more history than the selected tail retrieved —
// nudges the user toward "All" or a wider range instead of assuming a quiet container.
const logsTruncated = computed(() => (
  logsLineCap.value !== 'all' && logsLines.value.length >= Number(logsLineCap.value)
))

const isNodeTarget = computed(() => props.targetType === 'node')

// A node's logs are its agent's, which need only the agent's session: an online or degraded agent
// (Docker unreachable, socket up) serves them. Anything else — offline, or a status nobody knows —
// does not, which is the same answer Node Detail's own button gives.
const hasLogs = computed(() => (
  props.targetType !== 'task'
  && (!isNodeTarget.value || (!!props.agentId && agentServesOwnLogs(props.agentStatus)))
))

// A terminal attaches to a container, so only a container or a service (through one of its tasks)
// has one.
const hasTerminal = computed(() => props.targetType === 'container' || props.targetType === 'service')

// The tab the drawer can actually show: one this target does not have falls back to Inspect.
function availableTab(tab: RuntimeTab | undefined): RuntimeTab {
  if (tab === 'logs' && hasLogs.value) return 'logs'
  if (tab === 'terminal' && hasTerminal.value) return 'terminal'
  return 'inspect'
}

activeTab.value = availableTab(props.initialTab)

// Container targets attach directly; service targets resolve to one of their running task
// containers (picked below), since the terminal wire protocol always addresses one container.
const terminalContainerIdResolved = computed(() => (
  props.targetType === 'container' ? props.targetId : terminalContainerId.value
))

function targetLabel(type: RuntimeTargetType): string {
  if (type === 'service') return t('drawer.targetLabel.service')
  if (type === 'node') return t('drawer.targetLabel.node')
  if (type === 'task') return t('drawer.targetLabel.task')
  return t('drawer.targetLabel.container')
}

// fallow-ignore-next-line complexity
function updateLogsRange(value: DateRangeValue | null, presetKey: string | null) {
  logsRangeUserSet.value = true
  if (!value?.from || !value.to) {
    logsRangeLabel.value = t('drawer.range.allTime')
    logsRange.value = null
    restartLogs()
    return
  }
  const presetLabels: Record<string, string> = {
    '15m': t('drawer.range.preset15m'),
    '1h': t('drawer.range.preset1h'),
    '6h': t('drawer.range.preset6h'),
    '24h': t('drawer.range.preset24h'),
    '7d': t('drawer.range.preset7d'),
  }
  logsRangeLabel.value = presetKey && presetLabels[presetKey]
    ? presetLabels[presetKey]
    : `${shortDateTime(value.from)} -> ${shortDateTime(value.to)}`
  logsRange.value = value
  restartLogs()
}

function shortDateTime(value: Date): string {
  return value.toLocaleString([], {
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    month: 'short',
  })
}

// fallow-ignore-next-line complexity
async function loadInspect() {
  if (!props.open || activeTab.value !== 'inspect') return
  const request = ++inspectRequest
  inspectLoading.value = true
  inspectError.value = null
  const previous = inspectData.value
  inspectData.value = null
  try {
    const data = props.targetType === 'service'
      ? await inspectService(props.targetId)
      : props.targetType === 'node'
        ? await inspectNode(props.targetId)
        : props.targetType === 'task'
          ? await getTask(props.targetId)
          : await inspectContainer(props.targetId)
    if (request !== inspectRequest) return
    if (previous && JSON.stringify(previous) !== JSON.stringify(data)) {
      prevInspectData.value = previous
    }
    inspectData.value = data
  } catch (err) {
    if (request !== inspectRequest) return
    inspectError.value = err instanceof Error ? err.message : 'Failed to load inspect data'
  } finally {
    if (request === inspectRequest) inspectLoading.value = false
  }
}

function formatLogLine(line: LogLine): string {
  const prefix = logsShowTimestamps.value && line.ts ? `${line.ts} ` : ''
  const stream = line.stream ? `[${line.stream}] ` : ''
  return `${prefix}${stream}${line.line}`
}

function stopRenewing() {
  if (renewTimer) clearInterval(renewTimer)
  renewTimer = null
}

// Keeps an agent stream's lease. A stream the controller no longer knows has been reclaimed, and
// the view says so rather than waiting on lines that will not come.
function renewAgentStream(streamId: string) {
  stopRenewing()
  renewTimer = setInterval(() => {
    renewLogStream(streamId).catch((err: unknown) => {
      // A stream that already ended was unregistered by that end; the 404 says nothing new.
      if (!(err instanceof ApiError) || err.status !== 404 || activeStreamId !== streamId || logsEnded.value) return
      stopRenewing()
      logsEnded.value = true
      logsEndReason.value = 'expired'
    })
  }, AGENT_STREAM_RENEW_MS)
}

// The page is going away — a reload, a closed tab, or into the back/forward cache — and unmount
// will not run. The stop is sent with keepalive so it outlives the page, and the controller frees
// the stream now rather than when its lease runs out.
function stopOnPageHide() {
  cleanupLogs({ keepalive: true })
}

// A page restored from the back/forward cache had its stream stopped on the way in; it starts a
// fresh one if the logs are what it was showing.
function resumeOnPageShow(event: PageTransitionEvent) {
  if (event.persisted) void startLogs()
}

function cleanupLogs(options: { keepalive?: boolean } = {}) {
  stopRenewing()
  logsRequest++
  unsubscribeLogs?.()
  unsubscribeLogs = null
  const streamId = activeStreamId
  activeStreamId = null
  if (streamId) void stopLogStream(streamId, options).catch(() => {})
  logsLoading.value = false
}

function restartLogs() {
  if (!props.open || activeTab.value !== 'logs') return
  cleanupLogs()
  void startLogs()
}

function toggleLive() {
  logsLive.value = !logsLive.value
  restartLogs()
}

// The agent keeps its recent lines in memory, so its stream takes a line count and nothing else;
// "all" asks for every retained line.
function startNodeAgentLogs() {
  return startAgentLogs(props.agentId ?? '', {
    follow: logsLive.value,
    tail: logsLineCap.value === 'all' ? 0 : Number(logsLineCap.value),
  })
}

function buildLogsOptions(): LogsStartOptions {
  const opts: LogsStartOptions = {
    follow: logsLive.value,
    tail: logsLineCap.value,
  }
  if (logsRange.value?.from) opts.since = logsRange.value.from.toISOString()
  if (logsRange.value?.to) opts.until = logsRange.value.to.toISOString()
  return opts
}

function downloadLogs() {
  const text = filteredLogLines.value.map(formatLogLine).join('\n')
  const blob = new Blob([text], { type: 'text/plain' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `${props.targetType}-${props.targetId}-logs.txt`
  link.click()
  URL.revokeObjectURL(url)
}

// fallow-ignore-next-line complexity
async function startLogs() {
  if (!props.open || activeTab.value !== 'logs' || activeStreamId || logsLoading.value) return
  if (!isNodeTarget.value && !logsRangeUserSet.value) logsRange.value = resolvePreset('15m').getRange()
  const request = ++logsRequest
  logsLoading.value = true
  logsError.value = null
  logsEnded.value = false
  logsEndCode.value = null
  logsEndMessage.value = null
  logsEndReason.value = null
  logsLines.value = []
  try {
    const started = isNodeTarget.value
      ? await startNodeAgentLogs()
      : props.targetType === 'service'
        ? await startServiceLogs(props.targetId, buildLogsOptions())
        : await startContainerLogs(props.targetId, buildLogsOptions())
    if (request !== logsRequest) {
      void stopLogStream(started.streamId)
      return
    }
    activeStreamId = started.streamId
    if (isNodeTarget.value) renewAgentStream(started.streamId)
    unsubscribeLogs = subscribeLogStream(
      started.streamId,
      (lines) => { logsLines.value = [...logsLines.value, ...lines] },
      (info: LogEndInfo) => {
        // An ended stream is no longer the controller's to renew.
        stopRenewing()
        logsEnded.value = true
        logsEndCode.value = info.code ?? null
        logsEndMessage.value = info.message ?? null
        logsEndReason.value = info.reason ?? null
      },
    )
  } catch (err) {
    if (request !== logsRequest) return
    logsError.value = err instanceof Error ? err.message : t('drawer.logs.starting')
  } finally {
    if (request === logsRequest) logsLoading.value = false
  }
}

// Resolves the running task/container list for a service's Terminal tab (roadmap §16.3:
// "choose container/task when multiple replicas exist"). Container targets skip this entirely.
// fallow-ignore-next-line complexity
async function loadTerminalTasks() {
  if (!props.open || activeTab.value !== 'terminal' || props.targetType !== 'service') return
  const request = ++terminalTasksRequest
  terminalTasksLoading.value = true
  terminalTasksError.value = null
  try {
    const res = await listTasks({ serviceId: props.targetId, currentState: 'running' })
    if (request !== terminalTasksRequest) return
    terminalContainers.value = res.items
      .filter((task): task is typeof task & { containerId: string } => !!task.containerId)
      .map((task) => ({
        containerId: task.containerId,
        label: task.slot != null ? `${props.targetId}.${task.slot}` : task.taskId.slice(0, 12),
      }))
    if (!terminalContainers.value.some((c) => c.containerId === terminalContainerId.value)) {
      // Auto-attach only when there is a single running task — with multiple replicas the
      // operator must explicitly pick one via the task selector rather than silently attaching.
      terminalContainerId.value = terminalContainers.value.length === 1
        ? terminalContainers.value[0].containerId
        : null
    }
  } catch (err) {
    if (request !== terminalTasksRequest) return
    terminalTasksError.value = err instanceof Error ? err.message : t('drawer.terminal.taskLoadError')
  } finally {
    if (request === terminalTasksRequest) terminalTasksLoading.value = false
  }
}

async function copyJson() {
  if (!inspectText.value) return
  try {
    await navigator.clipboard.writeText(inspectText.value)
    copied.value = true
    if (copyTimer) clearTimeout(copyTimer)
    copyTimer = setTimeout(() => {
      copied.value = false
    }, 1400)
  } catch {
    inspectError.value = t('drawer.inspect.copyError')
  }
}

function onKeyDown(event: KeyboardEvent) {
  if (!props.open || event.key !== 'Escape' || !fullScreen.value) return
  event.preventDefault()
  event.stopPropagation()
  fullScreen.value = false
}

// The drawer's own keys: `F` for Pane Control and L/T/I for its three tabs
// (docs/features/ui/keyboard-shortcuts.md). While the drawer is open it is the surface the operator
// is looking at, and the detail page underneath is inert — so if the drawer registered nothing, no
// letter would do anything at all.
//
// The owner points at the drawer's portalled content rather than this component's mount site: the
// content is teleported to the body, and a registration located at the mount site would be judged
// to be outside the drawer it belongs to.
//
// Registered only while open, and released on close. This component is mounted persistently on
// every card and detail page — forty cards on a list page are forty of these — so a registration
// that outlived its open drawer would answer `F` from a panel nobody can see, flipping a hidden
// drawer to full screen and swallowing the key.
const contentRef = useTemplateRef<ComponentPublicInstance>('contentRef')
const shortcuts = useShortcutContext()

// Whether the phone replica picker is open. Held here rather than in the terminal tab so closing the
// drawer can reset it.
const replicaSheetOpen = ref(false)

function contentElement(): Element | null {
  return (contentRef.value?.$el as Element | undefined) ?? null
}

function drawerEntityType(kind: RuntimeTargetType): ShortcutEntityType {
  if (kind === 'container') return 'container'
  if (kind === 'node') return 'node'

  return 'workload'
}

const drawerTabActions = computed(() => ({
  ...(hasLogs.value ? { L: () => { activeTab.value = 'logs' } } : {}),
  ...(hasTerminal.value ? { T: () => { activeTab.value = 'terminal' } } : {}),
  I: () => { activeTab.value = 'inspect' },
}))

let releaseShortcuts: (() => void)[] = []

// Re-made whenever what it says would change — opened or closed, a different target kind, a tab set
// that gained or lost logs. A registration is read as given, never observed, so replacing it is how
// it stays true.
watch(() => [props.open, props.targetType, drawerTabActions.value] as const, ([isOpen, kind]) => {
  for (const release of releaseShortcuts) release()
  releaseShortcuts = []

  if (!isOpen) return

  const owner = { owner: contentElement }

  releaseShortcuts = [
    shortcuts.registerFullScreen(() => { fullScreen.value = !fullScreen.value }, owner),
    shortcuts.registerActions({
      // What the ? overlay calls this group. A node drawer is a node's, not a workload's; a task
      // has no entity of its own in that vocabulary and reads as the workload it belongs to.
      entityType: drawerEntityType(kind),
      defs: kind === 'container' ? containerActions : workloadActions,
      actions: drawerTabActions.value,
    }, owner),
  ]
}, { immediate: true })

onUnmounted(() => {
  for (const release of releaseShortcuts) release()
})

watch(
  () => [props.open, props.initialTab, props.targetType, props.targetId] as const,
  ([open, tab], [, , prevType, prevId]) => {
    if (!open) {
      fullScreen.value = false
      replicaSheetOpen.value = false
      copied.value = false
      return
    }
    if (props.targetType !== prevType || props.targetId !== prevId) {
      prevInspectData.value = null
      logsRangeUserSet.value = false
      logsRange.value = null
      logsRangeLabel.value = t('drawer.range.preset15m')
      terminalContainers.value = []
      terminalContainerId.value = null
    }
    activeTab.value = availableTab(tab)
    inspectView.value = 'pretty'
  },
)

// An agent that goes offline while its logs are open takes the tab with it; the stream it was
// feeding ends on its own.
watch(hasLogs, (available) => {
  if (!available && activeTab.value === 'logs') activeTab.value = 'inspect'
})

watch(
  () => [props.open, activeTab.value, props.targetType, props.targetId] as const,
  ([open]) => {
    if (!open) return
    void loadInspect()
  },
  { immediate: true },
)

watch(
  () => [props.open, activeTab.value, props.targetType, props.targetId] as const,
  ([open, tab]) => {
    if (!open || tab !== 'logs') {
      cleanupLogs()
      return
    }
    void startLogs()
  },
  { immediate: true },
)

// tail size determines how much history the engine sends at stream start —
// it cannot be changed mid-stream, so a new value requires a fresh stream.
watch(logsLineCap, () => restartLogs())

watch(
  () => [props.open, activeTab.value, props.targetType, props.targetId] as const,
  ([open, tab]) => {
    if (open && tab === 'terminal') void loadTerminalTasks()
  },
  { immediate: true },
)

onMounted(() => {
  window.addEventListener('keydown', onKeyDown, true)
  window.addEventListener('pagehide', stopOnPageHide)
  window.addEventListener('pageshow', resumeOnPageShow)
})

onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown, true)
  window.removeEventListener('pagehide', stopOnPageHide)
  window.removeEventListener('pageshow', resumeOnPageShow)
  cleanupLogs()
  if (copyTimer) clearTimeout(copyTimer)
})
</script>

<template>
  <DialogRoot
    :open="open"
    @update:open="(value) => !value && emit('close')"
  >
    <DialogPortal>
      <DialogOverlay class="runtime-scrim" />
      <DialogContent
        ref="contentRef"
        :class="[
          'runtime-drawer',
          { 'runtime-drawer--full': fullScreen },
        ]"
      >
        <div class="runtime-header">
          <component
            :is="tabIcon"
            :size="17"
            :stroke-width="1.75"
            class="runtime-header__icon"
            aria-hidden="true"
          />
          <div class="runtime-header__copy">
            <DialogTitle class="runtime-header__title">
              {{ title }}
            </DialogTitle>
            <div class="runtime-header__subtitle">
              {{ subtitle || targetLabel(targetType) }}
            </div>
          </div>
          <div class="runtime-header__actions">
            <div
              class="runtime-tabs"
              role="tablist"
              :aria-label="t('drawer.tabs.ariaLabel')"
            >
              <button
                v-if="hasLogs"
                class="runtime-tab"
                :class="{ active: activeTab === 'logs' }"
                type="button"
                role="tab"
                :aria-selected="activeTab === 'logs'"
                @click="activeTab = 'logs'"
              >
                {{ isNodeTarget ? t('drawer.tabs.agentLogs') : t('drawer.tabs.logs') }}
              </button>
              <button
                v-if="hasTerminal"
                class="runtime-tab"
                :class="{ active: activeTab === 'terminal' }"
                type="button"
                role="tab"
                :aria-selected="activeTab === 'terminal'"
                @click="activeTab = 'terminal'"
              >
                {{ t('drawer.tabs.terminal') }}
              </button>
              <button
                class="runtime-tab"
                :class="{ active: activeTab === 'inspect' }"
                type="button"
                role="tab"
                :aria-selected="activeTab === 'inspect'"
                @click="activeTab = 'inspect'"
              >
                {{ t('drawer.tabs.inspect') }}
              </button>
            </div>
            <button
              class="runtime-icon-btn runtime-icon-btn--full"
              type="button"
              :aria-label="fullScreen ? t('drawer.header.exitFullScreen') : t('drawer.header.fullScreen')"
              :aria-pressed="fullScreen"
              @click="fullScreen = !fullScreen"
            >
              <component
                :is="fullScreen ? Minimize2 : Maximize2"
                :size="15"
                aria-hidden="true"
              />
            </button>
            <button
              class="runtime-icon-btn"
              type="button"
              :aria-label="t('drawer.header.close')"
              @click="emit('close')"
            >
              <X
                :size="16"
                aria-hidden="true"
              />
            </button>
          </div>
        </div>

        <LogsTab
          v-if="activeTab === 'logs'"
          v-model:logs-line-cap="logsLineCap"
          v-model:logs-show-timestamps="logsShowTimestamps"
          v-model:logs-wrap="logsWrap"
          v-model:logs-search="logsSearch"
          :logs-live="logsLive"
          :logs-loading="logsLoading"
          :logs-error="logsError"
          :logs-ended="logsEnded"
          :logs-end-code="logsEndCode"
          :logs-end-message="logsEndMessage"
          :logs-end-reason="logsEndReason"
          :logs-stream-header="logsStreamHeader"
          :logs-truncated-note="logsTruncatedNote"
          :show-range="!isNodeTarget"
          :logs-truncated="logsTruncated"
          :logs-cap-label="logsCapLabel"
          :filtered-log-lines="filteredLogLines"
          :format-log-line="formatLogLine"
          @toggle-live="toggleLive"
          @range-change="updateLogsRange"
          @download="downloadLogs"
        />

        <TerminalTab
          v-else-if="activeTab === 'terminal'"
          v-model:terminal-container-id="terminalContainerId"
          v-model:replica-sheet-open="replicaSheetOpen"
          :open="open"
          :target-type="targetType"
          :terminal-containers="terminalContainers"
          :terminal-tasks-loading="terminalTasksLoading"
          :terminal-tasks-error="terminalTasksError"
          :terminal-container-id-resolved="terminalContainerIdResolved"
        />

        <InspectTab
          v-else
          v-model:inspect-view="inspectView"
          :target-label="targetLabel(targetType)"
          :inspect-text="inspectText"
          :inspect-loading="inspectLoading"
          :inspect-error="inspectError"
          :copied="copied"
          :has-diff="hasDiff"
          :diff-lines="diffLines"
          @copy="copyJson"
        />
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
