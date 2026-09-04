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
  AlertCircle,
  Check,
  Clock,
  Copy,
  Download,
  FileJson,
  List,
  Loader2,
  Maximize2,
  Minimize2,
  ScrollText,
  SquareTerminal,
  WrapText,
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
import { Sheet, SheetContent, SheetHeader, SheetTitle, SheetTrigger } from '@/components/ui/sheet'
import { useIsCompact } from '@/composables/useMediaQuery'
import { useSwipeDismiss } from '@/composables/useSwipeDismiss'
import { containerActions, workloadActions } from '@/actions/actionDefs'
import { inspectContainer } from '@/api/containers'
import { inspectService } from '@/api/services'
import { inspectNode } from '@/api/nodes'
import { getTask } from '@/api/tasks'
import {
  startContainerLogs,
  startServiceLogs,
  stopLogStream,
  type LogLine,
  type LogsStartOptions,
} from '@/api/logs'
import { subscribeLogStream, type LogEndInfo } from '@/api/logEvents'
import { listTasks } from '@/api/tasks'
import RangePicker from '@/components/RangePicker.vue'
import SearchInput from '@/components/SearchInput.vue'
import TerminalSession from '@/components/TerminalSession.vue'
import { resolvePreset, type DateRangeValue } from '@/lib/pickers'

type RuntimeTab = 'logs' | 'terminal' | 'inspect'
type RuntimeTargetType = 'service' | 'container' | 'node' | 'task'

interface JsonToken {
  text: string
  kind: 'plain' | 'key' | 'string' | 'number' | 'boolean' | 'null'
}

const props = withDefaults(defineProps<{
  open: boolean
  targetType: RuntimeTargetType
  targetId: string
  title: string
  subtitle?: string | null
  initialTab?: RuntimeTab
}>(), {
  initialTab: 'inspect',
  subtitle: null,
})

const emit = defineEmits<{
  close: []
}>()

const activeTab = ref<RuntimeTab>(props.initialTab ?? 'inspect')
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

const inspectTokens = computed(() => tokenizeJson(inspectText.value))

const hasDiff = computed(() => {
  if (!prevInspectData.value || !inspectData.value) return false
  return JSON.stringify(prevInspectData.value) !== JSON.stringify(inspectData.value)
})

type DiffLine = { kind: 'added' | 'removed' | 'context'; text: string }

// fallow-ignore-next-line complexity
function computeDiff(prev: unknown, next: unknown): DiffLine[] {
  const oldLines = JSON.stringify(prev, null, 2).split('\n')
  const newLines = JSON.stringify(next, null, 2).split('\n')
  const m = oldLines.length
  const n = newLines.length
  const lcs: number[][] = Array.from({ length: m + 1 }, () => new Array(n + 1).fill(0))
  for (let i = 1; i <= m; i++) {
    for (let j = 1; j <= n; j++) {
      lcs[i][j] = oldLines[i - 1] === newLines[j - 1]
        ? lcs[i - 1][j - 1] + 1
        : Math.max(lcs[i - 1][j], lcs[i][j - 1])
    }
  }
  const result: DiffLine[] = []
  let i = m; let j = n
  while (i > 0 || j > 0) {
    if (i > 0 && j > 0 && oldLines[i - 1] === newLines[j - 1]) {
      result.unshift({ kind: 'context', text: oldLines[i - 1] })
      i--; j--
    } else if (j > 0 && (i === 0 || lcs[i][j - 1] >= lcs[i - 1][j])) {
      result.unshift({ kind: 'added', text: `+ ${newLines[j - 1]}` })
      j--
    } else {
      result.unshift({ kind: 'removed', text: `- ${oldLines[i - 1]}` })
      i--
    }
  }
  return result
}

const diffLines = computed<DiffLine[]>(() => {
  if (!hasDiff.value || !prevInspectData.value || !inspectData.value) return []
  return computeDiff(prevInspectData.value, inspectData.value)
})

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

const logsStreamHeader = computed(() => (
  t('drawer.logs.streamHeader', { targetId: props.targetId, range: logsRangeLabel.value, cap: logsCapLabel.value })
))

// True when the engine may hold more history than the selected tail retrieved —
// nudges the user toward "All" or a wider range instead of assuming a quiet container.
const logsTruncated = computed(() => (
  logsLineCap.value !== 'all' && logsLines.value.length >= Number(logsLineCap.value)
))

const hasLogs = computed(() => props.targetType !== 'node' && props.targetType !== 'task')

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

function cleanupLogs() {
  logsRequest++
  unsubscribeLogs?.()
  unsubscribeLogs = null
  const streamId = activeStreamId
  activeStreamId = null
  if (streamId) void stopLogStream(streamId)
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
  if (!logsRangeUserSet.value) logsRange.value = resolvePreset('15m').getRange()
  const request = ++logsRequest
  logsLoading.value = true
  logsError.value = null
  logsEnded.value = false
  logsEndCode.value = null
  logsEndMessage.value = null
  logsEndReason.value = null
  logsLines.value = []
  try {
    const options = buildLogsOptions()
    const started = props.targetType === 'service'
      ? await startServiceLogs(props.targetId, options)
      : await startContainerLogs(props.targetId, options)
    if (request !== logsRequest) {
      void stopLogStream(started.streamId)
      return
    }
    activeStreamId = started.streamId
    unsubscribeLogs = subscribeLogStream(
      started.streamId,
      (lines) => { logsLines.value = [...logsLines.value, ...lines] },
      (info: LogEndInfo) => {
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

// fallow-ignore-next-line complexity
function tokenizeJson(text: string): JsonToken[] {
  if (!text) return []
  const tokens: JsonToken[] = []
  const re = /("(?:\\u[a-fA-F0-9]{4}|\\[^u]|[^\\"])*"\s*:|"(?:\\u[a-fA-F0-9]{4}|\\[^u]|[^\\"])*"|\btrue\b|\bfalse\b|\bnull\b|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)/g
  let last = 0
  for (const match of text.matchAll(re)) {
    const index = match.index ?? 0
    if (index > last) tokens.push({ text: text.slice(last, index), kind: 'plain' })
    const value = match[0]
    tokens.push({ text: value, kind: jsonTokenKind(value) })
    last = index + value.length
  }
  if (last < text.length) tokens.push({ text: text.slice(last), kind: 'plain' })
  return tokens
}

// fallow-ignore-next-line complexity
function jsonTokenKind(value: string): JsonToken['kind'] {
  if (value.startsWith('"')) return value.trimEnd().endsWith(':') ? 'key' : 'string'
  if (value === 'true' || value === 'false') return 'boolean'
  if (value === 'null') return 'null'
  return 'number'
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
const isCompact = useIsCompact()

// The replica picker, on a phone. Closing it is what enters the terminal, so the swipe that
// dismisses a full sheet has to leave the choice untouched — it only closes.
const replicaSheetOpen = ref(false)
const replicaSwipe = useSwipeDismiss(() => { replicaSheetOpen.value = false })

const selectedReplicaLabel = computed(() =>
  terminalContainers.value.find((option) => option.containerId === terminalContainerId.value)?.label
  ?? t('drawer.terminal.chooseTask'),
)

function selectReplica(containerId: string) {
  terminalContainerId.value = containerId
  replicaSheetOpen.value = false
}

function contentElement(): Element | null {
  return (contentRef.value?.$el as Element | undefined) ?? null
}

function drawerEntityType(kind: RuntimeTargetType): ShortcutEntityType {
  if (kind === 'container') return 'container'
  if (kind === 'node') return 'node'

  return 'workload'
}

const drawerTabActions = computed(() => ({
  ...(hasLogs.value
    ? {
        L: () => { activeTab.value = 'logs' },
        T: () => { activeTab.value = 'terminal' },
      }
    : {}),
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
    activeTab.value = tab ?? 'inspect'
    inspectView.value = 'pretty'
  },
)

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
})

onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown, true)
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
                {{ t('drawer.tabs.logs') }}
              </button>
              <button
                v-if="hasLogs"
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

        <section
          v-if="activeTab === 'logs'"
          class="runtime-logs"
          role="tabpanel"
          :aria-label="t('drawer.logs.sectionAriaLabel')"
        >
          <div class="runtime-toolbar logs-toolbar">
            <button
              class="logs-toggle"
              :class="{ on: logsLive }"
              type="button"
              :aria-pressed="logsLive"
              :title="t('drawer.logs.liveTailTitle')"
              @click="toggleLive"
            >
              <span
                class="logs-led"
                aria-hidden="true"
              />
              {{ t('drawer.logs.liveTail') }}
            </button>

            <div class="logs-range">
              <RangePicker
                default-preset="15m"
                trigger-class="logs-rangepick"
                :presets="['15m', '1h', '6h', '24h', '7d']"
                :max="new Date()"
                :minute-step="1"
                @change="updateLogsRange"
              />
            </div>

            <label
              class="logs-select"
              :title="t('drawer.logs.lineLimit')"
            >
              <List
                :size="13"
                :stroke-width="1.75"
                class="faint"
                aria-hidden="true"
              />
              <select
                v-model="logsLineCap"
                :aria-label="t('drawer.logs.lineLimitAriaLabel')"
              >
                <option value="100">{{ t('drawer.logs.lines100') }}</option>
                <option value="500">{{ t('drawer.logs.lines500') }}</option>
                <option value="1000">{{ t('drawer.logs.lines1000') }}</option>
                <option value="5000">{{ t('drawer.logs.lines5000') }}</option>
                <option value="all">{{ t('drawer.logs.linesAll') }}</option>
              </select>
            </label>

            <button
              class="logs-toggle"
              :class="{ on: logsShowTimestamps }"
              type="button"
              :aria-pressed="logsShowTimestamps"
              @click="logsShowTimestamps = !logsShowTimestamps"
            >
              <Clock
                :size="13"
                :stroke-width="1.75"
                aria-hidden="true"
              />
              {{ t('drawer.logs.timestamps') }}
            </button>

            <button
              class="logs-toggle"
              :class="{ on: logsWrap }"
              type="button"
              :aria-pressed="logsWrap"
              @click="logsWrap = !logsWrap"
            >
              <WrapText
                :size="13"
                :stroke-width="1.75"
                aria-hidden="true"
              />
              {{ t('drawer.logs.wrap') }}
            </button>

            <SearchInput
              v-model="logsSearch"
              :placeholder="t('drawer.logs.search')"
              :max-width="180"
            />

            <button
              class="logs-toggle"
              type="button"
              :disabled="!filteredLogLines.length"
              :title="t('drawer.logs.downloadTitle')"
              @click="downloadLogs"
            >
              <Download
                :size="13"
                :stroke-width="1.75"
                aria-hidden="true"
              />
              {{ t('drawer.logs.download') }}
            </button>
          </div>

          <div
            class="logs-view"
            :class="{ wrap: logsWrap }"
          >
            <div class="ln">
              <span class="mg subtle">
                {{ logsStreamHeader }}
              </span>
            </div>
            <div
              v-if="logsTruncated"
              class="ln"
            >
              <span class="mg subtle">{{ t('drawer.logs.truncatedNote', { cap: logsCapLabel }) }}</span>
            </div>
            <div
              v-if="logsLoading"
              class="runtime-state logs-empty"
            >
              <Loader2
                :size="16"
                class="spin"
                aria-hidden="true"
              />
              {{ t('drawer.logs.starting') }}
            </div>
            <div
              v-else-if="logsError"
              class="runtime-state runtime-state--error logs-empty"
            >
              {{ logsError }}
            </div>
            <div
              v-else-if="logsEndCode === 'log_driver_unsupported'"
              class="runtime-state runtime-state--error logs-empty"
            >
              <AlertCircle
                :size="15"
                aria-hidden="true"
              />
              {{ logsEndMessage || t('drawer.logs.driverUnsupported') }}
            </div>
            <div
              v-else-if="logsEndReason === 'error' && !filteredLogLines.length"
              class="runtime-state runtime-state--error logs-empty"
            >
              <AlertCircle
                :size="15"
                aria-hidden="true"
              />
              {{ logsEndMessage || t('drawer.logs.streamError') }}
            </div>
            <template v-else-if="filteredLogLines.length">
              <div
                v-for="(line, index) in filteredLogLines"
                :key="`${line.ts ?? ''}-${index}-${line.line}`"
                class="ln"
              >
                {{ formatLogLine(line) }}
              </div>
              <div
                v-if="logsEnded && logsEndReason === 'error'"
                class="ln"
              >
                <span class="mg runtime-state--error">{{ logsEndMessage || t('drawer.logs.streamError') }}</span>
              </div>
              <div
                v-else-if="logsEnded"
                class="ln"
              >
                <span class="mg subtle">{{ t('drawer.logs.ended') }}</span>
              </div>
            </template>
            <div
              v-else-if="logsSearch.trim()"
              class="runtime-state logs-empty"
            >
              {{ t('drawer.logs.noMatches') }}
            </div>
            <div
              v-else
              class="runtime-state logs-empty"
            >
              {{ t('drawer.logs.waiting') }}
            </div>
          </div>
        </section>

        <section
          v-else-if="activeTab === 'terminal'"
          class="runtime-terminal"
          role="tabpanel"
          :aria-label="t('drawer.terminal.sectionAriaLabel')"
        >
          <template v-if="targetType === 'service'">
            <div
              v-if="terminalTasksLoading"
              class="runtime-state term-empty"
            >
              <Loader2
                :size="16"
                class="spin"
                aria-hidden="true"
              />
              {{ t('drawer.terminal.loadingTasks') }}
            </div>
            <div
              v-else-if="terminalTasksError"
              class="runtime-state runtime-state--error term-empty"
            >
              {{ terminalTasksError }}
            </div>
            <div
              v-else-if="!terminalContainers.length"
              class="runtime-state term-empty"
            >
              {{ t('drawer.terminal.noRunningTask') }}
            </div>
            <!-- viewports.md: "desktop dropdown becomes a full-screen list on mobile; user picks
                 the replica, then enters terminal". A select on a phone opens the platform's own
                 picker over the terminal, and picking a replica is a decision worth a screen: the
                 labels are task names that do not fit a dropdown line. -->
            <div
              v-else-if="terminalContainers.length > 1 && isCompact"
              class="runtime-toolbar term-toolbar"
            >
              <Sheet v-model:open="replicaSheetOpen">
                <SheetTrigger as-child>
                  <button
                    type="button"
                    class="replica-trigger"
                  >
                    <span class="faint">{{ t('drawer.terminal.taskLabel') }}</span>
                    <span class="replica-trigger__value">{{ selectedReplicaLabel }}</span>
                  </button>
                </SheetTrigger>
                <!-- Geometry as utilities rather than a scoped rule: the sheet's content is
                     teleported to the body and never carries this component's scope id, so a
                     scoped selector would match nothing. -->
                <SheetContent
                  side="bottom"
                  class="top-0 h-dvh flex flex-col"
                >
                  <SheetHeader
                    class="replica-sheet__header"
                    v-on="replicaSwipe.handlers"
                  >
                    <SheetTitle>{{ t('drawer.terminal.chooseTask') }}</SheetTitle>
                  </SheetHeader>
                  <ul class="replica-list">
                    <li
                      v-for="option in terminalContainers"
                      :key="option.containerId"
                    >
                      <button
                        type="button"
                        class="replica-list__item"
                        :class="{ 'replica-list__item--active': option.containerId === terminalContainerId }"
                        @click="selectReplica(option.containerId)"
                      >
                        {{ option.label }}
                      </button>
                    </li>
                  </ul>
                </SheetContent>
              </Sheet>
            </div>
            <div
              v-else-if="terminalContainers.length > 1"
              class="runtime-toolbar term-toolbar"
            >
              <label class="logs-select">
                <span class="faint">{{ t('drawer.terminal.taskLabel') }}</span>
                <select
                  v-model="terminalContainerId"
                  :aria-label="t('drawer.terminal.taskSelectAriaLabel')"
                >
                  <option
                    :value="null"
                    disabled
                  >
                    {{ t('drawer.terminal.chooseTask') }}
                  </option>
                  <option
                    v-for="option in terminalContainers"
                    :key="option.containerId"
                    :value="option.containerId"
                  >
                    {{ option.label }}
                  </option>
                </select>
              </label>
            </div>
            <div
              v-if="terminalContainers.length > 1 && !terminalContainerId"
              class="runtime-state term-empty"
            >
              {{ t('drawer.terminal.chooseTaskPrompt') }}
            </div>
          </template>
          <TerminalSession
            v-if="open && terminalContainerIdResolved"
            :key="terminalContainerIdResolved"
            :container-id="terminalContainerIdResolved"
          />
        </section>

        <section
          v-else
          class="runtime-inspect"
          role="tabpanel"
          :aria-label="t('drawer.inspect.sectionAriaLabel')"
        >
          <div class="runtime-toolbar inspect-toolbar">
            <span class="inspect-target">
              {{ t('drawer.inspect.inspect') }}
              <strong>{{ targetLabel(targetType) }}</strong>
            </span>
            <div
              class="seg seg-sm"
              role="group"
              :aria-label="t('drawer.inspect.formatAriaLabel')"
            >
              <button
                class="seg-btn"
                :class="{ on: inspectView === 'pretty' }"
                type="button"
                :aria-pressed="inspectView === 'pretty'"
                @click="inspectView = 'pretty'"
              >
                {{ t('drawer.inspect.pretty') }}
              </button>
              <button
                class="seg-btn"
                :class="{ on: inspectView === 'raw' }"
                type="button"
                :aria-pressed="inspectView === 'raw'"
                @click="inspectView = 'raw'"
              >
                {{ t('drawer.inspect.raw') }}
              </button>
              <button
                v-if="hasDiff"
                class="seg-btn"
                :class="{ on: inspectView === 'diff' }"
                type="button"
                :aria-pressed="inspectView === 'diff'"
                @click="inspectView = 'diff'"
              >
                {{ t('drawer.inspect.diff') }}
              </button>
            </div>
            <button
              class="runtime-copy"
              type="button"
              :disabled="!inspectText || inspectLoading"
              @click="copyJson"
            >
              <component
                :is="copied ? Check : Copy"
                :size="14"
                aria-hidden="true"
              />
              {{ copied ? t('drawer.inspect.copied') : t('drawer.inspect.copyJson') }}
            </button>
          </div>

          <div
            class="json-view"
            :class="{ raw: inspectView === 'raw' }"
          >
            <div
              v-if="inspectLoading"
              class="runtime-state"
            >
              <Loader2
                :size="16"
                class="spin"
                aria-hidden="true"
              />
              {{ t('drawer.inspect.loading') }}
            </div>
            <div
              v-else-if="inspectError"
              class="runtime-state runtime-state--error"
            >
              {{ inspectError }}
            </div>
            <pre
              v-else-if="inspectView === 'diff' && hasDiff"
              class="diff-view"
            ><span
              v-for="(line, index) in diffLines"
              :key="index"
              :class="`diff-line diff-line--${line.kind}`"
            >{{ line.text }}
</span></pre>
            <pre v-else-if="inspectText"><span
              v-for="(token, index) in inspectTokens"
              :key="index"
              :class="token.kind !== 'plain' ? `json-token json-token--${token.kind}` : undefined"
            >{{ token.text }}</span></pre>
            <div
              v-else
              class="runtime-state"
            >
              {{ t('drawer.inspect.noData') }}
            </div>
          </div>
        </section>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>

<style scoped>
/* The replica picker on a phone: a full-screen list rather than a dropdown, per viewports.md. */
.replica-trigger {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  min-height: 44px;
  width: 100%;
  padding: 0 var(--space-3);
  background: var(--surface-2);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  color: var(--fg);
  font-size: var(--text-sm);
  text-align: left;
}

.replica-trigger__value {
  font-family: var(--font-mono);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* The header is the swipe handle, so it takes the whole pointer sequence rather than scrolling. */
.replica-sheet__header {
  touch-action: none;
}

.replica-list {
  list-style: none;
  margin: 0;
  padding: var(--space-3) 0 env(safe-area-inset-bottom, 0px);
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}

.replica-list__item {
  width: 100%;
  min-height: 44px;
  padding: 0 var(--space-3);
  border: 1px solid transparent;
  border-radius: var(--radius-md);
  background: none;
  color: var(--fg);
  font-family: var(--font-mono);
  font-size: var(--text-sm);
  text-align: left;
}

.replica-list__item--active {
  background: var(--surface-2);
  border-color: var(--border-default);
}

.replica-list__item:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: -2px;
}

.runtime-scrim {
  position: fixed;
  inset: 0;
  z-index: 40;
  background: var(--scrim);
  backdrop-filter: blur(2px);
  opacity: 0;
  animation: runtime-fade var(--dur-base) var(--ease-out) forwards;
}

.runtime-drawer {
  position: fixed;
  top: 0;
  right: 0;
  bottom: 0;
  z-index: 41;
  width: 760px;
  max-width: 92vw;
  display: flex;
  flex-direction: column;
  padding: 0;
  border-left: 1px solid var(--border-default);
  background: var(--surface-1);
  box-shadow: var(--shadow-pop);
  transform: translateX(12px);
  opacity: 0;
  animation: runtime-slidein var(--dur-slow) var(--ease-out) forwards;
}

.runtime-drawer--full {
  left: 0;
  right: 0;
  width: 100vw;
  max-width: 100vw;
  border-left: none;
}

.runtime-header {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  padding: var(--space-3-5) var(--space-4);
  border-bottom: 1px solid var(--border-subtle);
}

.runtime-header__icon {
  color: var(--fg-subtle);
  flex: none;
}

.runtime-header__copy {
  min-width: 0;
}

.runtime-header__actions {
  display: flex;
  align-items: center;
  gap: var(--space-0-5);
  margin-left: auto;
  flex: none;
}

.runtime-header__title {
  display: block;
  margin: 0;
  overflow: hidden;
  color: var(--fg);
  font-size: var(--text-base);
  font-weight: var(--weight-semibold);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.runtime-header__subtitle {
  overflow: hidden;
  color: var(--fg-muted);
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.runtime-tabs {
  display: inline-flex;
  align-items: center;
  gap: var(--space-0-5);
}

.runtime-tab {
  height: 32px;
  display: flex;
  align-items: center;
  gap: var(--space-2);
  margin-bottom: -1px;
  padding: 0 var(--space-3-5);
  border: 0 solid transparent;
  border-bottom-width: 2px;
  background: none;
  color: var(--fg-subtle);
  cursor: pointer;
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
}

.runtime-tab:hover {
  color: var(--fg);
}

.runtime-tab.active {
  color: var(--fg);
  border-bottom-color: var(--primary);
}

.runtime-icon-btn {
  height: 34px;
  min-width: 34px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  background: var(--surface-2);
  color: var(--fg-muted);
  cursor: pointer;
}

.runtime-icon-btn--full {
  margin-left: var(--space-2);
}

.runtime-icon-btn:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.runtime-terminal {
  min-height: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
}

.term-toolbar {
  flex-wrap: wrap;
}

.term-empty {
  padding: var(--space-3-5) var(--space-4);
}

.runtime-logs {
  min-height: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  background: var(--term-bg);
}

.logs-toolbar {
  flex-wrap: wrap;
}

.logs-toggle,
.logs-select {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: calc(var(--space-6) + var(--space-1));
  padding: 0 var(--space-2-5);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  background: var(--surface-2);
  color: var(--fg-muted);
  cursor: pointer;
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
}

.logs-toggle:hover,
.logs-select:hover {
  border-color: var(--border-default);
  color: var(--fg);
}

.logs-toggle.on {
  border-color: var(--primary-border);
  background: var(--primary-bg);
  color: var(--primary);
}

.logs-toggle:focus-visible,
.logs-select:focus-within {
  outline: var(--space-0-5) solid var(--ring);
  outline-offset: var(--space-0-5);
}

.logs-toggle:disabled {
  cursor: not-allowed;
  opacity: 0.5;
}

.logs-led {
  width: var(--space-1-5);
  height: var(--space-1-5);
  border-radius: var(--radius-full);
  background: currentColor;
  box-shadow: 0 0 0 var(--space-1) color-mix(in oklch, currentColor 18%, transparent);
}

.logs-select select {
  border: none;
  outline: none;
  background: transparent;
  color: inherit;
  font: inherit;
}

.logs-range {
  position: relative;
  display: inline-flex;
  align-items: center;
  flex: none;
  gap: var(--space-1);
}

.faint {
  color: var(--fg-faint);
}

.logs-view {
  min-height: 0;
  flex: 1;
  overflow: auto;
  padding: var(--space-3-5) var(--space-4);
  color: var(--term-fg);
  font-family: var(--font-mono);
  font-size: var(--text-sm);
  line-height: var(--lh-relaxed);
  white-space: pre;
}

.logs-view.wrap {
  white-space: pre-wrap;
  word-break: break-word;
}

.ln {
  min-height: var(--space-5);
}

.mg.subtle {
  color: var(--fg-faint);
}

.logs-empty {
  max-width: 70ch;
  margin-top: var(--space-3);
  white-space: normal;
}

.runtime-inspect {
  min-height: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
}

.runtime-toolbar {
  min-height: 49px;
  box-sizing: border-box;
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  padding: var(--space-2) var(--space-3-5);
  border-bottom: 1px solid var(--border-subtle);
  background: var(--surface-1);
}

.inspect-target {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  color: var(--fg-subtle);
  font-size: var(--text-caption);
}

.inspect-target strong {
  color: var(--fg);
  font-family: var(--font-mono);
  font-weight: var(--weight-medium);
}

.seg {
  display: inline-flex;
  overflow: hidden;
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  background: var(--surface-1);
}

.seg-sm {
  background: var(--surface-2);
}

.seg-btn {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: 28px;
  padding: 0 var(--space-2-5);
  border: none;
  border-right: 1px solid var(--border-subtle);
  background: none;
  color: var(--fg-muted);
  cursor: pointer;
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
}

.seg-btn:last-child {
  border-right: none;
}

.seg-btn.on {
  background: var(--primary-bg);
  color: var(--primary);
}

.runtime-copy {
  height: 28px;
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  margin-left: auto;
  padding: 0 var(--space-2-5);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  background: transparent;
  color: var(--fg-muted);
  cursor: pointer;
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
}

.runtime-copy:hover:not(:disabled) {
  background: var(--surface-3);
  color: var(--fg);
}

.runtime-copy:disabled {
  cursor: not-allowed;
  opacity: 0.5;
}

.json-view {
  min-height: 0;
  flex: 1;
  overflow: auto;
  padding: var(--space-3-5) var(--space-4);
  background: var(--term-bg);
  color: var(--term-fg);
  font-family: var(--font-mono);
  font-size: var(--text-sm);
  line-height: 1.7;
}

.json-view pre {
  margin: 0;
  color: var(--term-fg);
  tab-size: 2;
  white-space: pre;
}

.json-view.raw pre {
  white-space: pre-wrap;
  word-break: break-all;
}

.json-token--key {
  color: var(--info);
}

.json-token--string {
  color: var(--ok);
}

.json-token--number {
  color: var(--warn);
}

.json-token--boolean {
  color: var(--release);
}

.json-token--null {
  color: var(--fg-faint);
}

.diff-view {
  display: block;
  white-space: pre;
  font-family: var(--font-mono);
  font-size: var(--text-sm);
  line-height: 1.6;
}

.diff-line--added {
  color: var(--color-success);
}

.diff-line--removed {
  color: var(--color-destructive);
}

.diff-line--context {
  color: var(--fg-muted);
}

.runtime-state {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  color: var(--fg-muted);
  font-family: var(--font-mono);
  font-size: var(--text-sm);
}

.runtime-state--error {
  color: var(--danger);
}

.spin {
  animation: runtime-spin 1s linear infinite;
}

@keyframes runtime-spin {
  to {
    transform: rotate(360deg);
  }
}

@keyframes runtime-fade {
  to {
    opacity: 1;
  }
}

@keyframes runtime-slidein {
  to {
    transform: none;
    opacity: 1;
  }
}

@media (min-width: 1680px) {
  .runtime-drawer:not(.runtime-drawer--full) {
    width: 920px;
  }
}

@media (max-width: 1180px) and (min-width: 769px) {
  .runtime-drawer:not(.runtime-drawer--full) {
    width: 70vw;
  }
}

@media (max-width: 768px) {
  .runtime-drawer {
    width: 100%;
    max-width: 100%;
    border-left: none;
  }

  .runtime-header {
    flex-wrap: wrap;
  }

  .runtime-header__copy {
    flex: 1;
  }

  .runtime-header__actions {
    width: 100%;
    margin-left: 0;
    overflow-x: auto;
  }

  .runtime-tabs {
    flex: 1;
    min-width: max-content;
  }

  .runtime-tab {
    justify-content: center;
    flex: 1;
    padding: 0 var(--space-3);
  }

  .runtime-toolbar {
    flex-wrap: wrap;
  }

  .inspect-target {
    width: 100%;
  }

  .runtime-copy {
    flex: 1;
  }
}
</style>
