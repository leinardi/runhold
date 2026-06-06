<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  Check,
  Copy,
  FileJson,
  Loader2,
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
import { inspectContainer } from '@/api/containers'
import { inspectService } from '@/api/services'

type RuntimeTab = 'logs' | 'terminal' | 'inspect'
type RuntimeTargetType = 'service' | 'container'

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
const inspectError = ref<string | null>(null)
const inspectLoading = ref(false)
const pretty = ref(true)
const copied = ref(false)

let inspectRequest = 0
let copyTimer: ReturnType<typeof setTimeout> | null = null

const tabIcon = computed(() => {
  if (activeTab.value === 'logs') return ScrollText
  if (activeTab.value === 'terminal') return SquareTerminal
  return FileJson
})

const inspectText = computed(() => {
  if (!inspectData.value) return ''
  return pretty.value ? JSON.stringify(inspectData.value, null, 2) : JSON.stringify(inspectData.value)
})

const inspectTokens = computed(() => tokenizeJson(inspectText.value))

function targetLabel(type: RuntimeTargetType): string {
  return type === 'service' ? 'workload' : 'container'
}

// fallow-ignore-next-line complexity
async function loadInspect() {
  if (!props.open || activeTab.value !== 'inspect') return
  const request = ++inspectRequest
  inspectLoading.value = true
  inspectError.value = null
  inspectData.value = null
  try {
    const data = props.targetType === 'service'
      ? await inspectService(props.targetId)
      : await inspectContainer(props.targetId)
    if (request !== inspectRequest) return
    inspectData.value = data
  } catch (err) {
    if (request !== inspectRequest) return
    inspectError.value = err instanceof Error ? err.message : 'Failed to load inspect data'
  } finally {
    if (request === inspectRequest) inspectLoading.value = false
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
    inspectError.value = 'Failed to copy JSON'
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

watch(
  () => [props.open, props.initialTab, props.targetType, props.targetId] as const,
  ([open, tab]) => {
    if (!open) {
      fullScreen.value = false
      copied.value = false
      return
    }
    activeTab.value = tab ?? 'inspect'
    pretty.value = true
  },
)

watch(
  () => [props.open, activeTab.value, props.targetType, props.targetId] as const,
  () => {
    void loadInspect()
  },
  { immediate: true },
)

onMounted(() => {
  window.addEventListener('keydown', onKeyDown, true)
})

onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown, true)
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
              aria-label="Runtime panel tabs"
            >
              <button
                class="runtime-tab"
                :class="{ active: activeTab === 'logs' }"
                type="button"
                role="tab"
                :aria-selected="activeTab === 'logs'"
                @click="activeTab = 'logs'"
              >
                Logs
              </button>
              <button
                class="runtime-tab"
                :class="{ active: activeTab === 'terminal' }"
                type="button"
                role="tab"
                :aria-selected="activeTab === 'terminal'"
                @click="activeTab = 'terminal'"
              >
                Terminal
              </button>
              <button
                class="runtime-tab"
                :class="{ active: activeTab === 'inspect' }"
                type="button"
                role="tab"
                :aria-selected="activeTab === 'inspect'"
                @click="activeTab = 'inspect'"
              >
                Inspect
              </button>
            </div>
            <button
              class="runtime-icon-btn runtime-icon-btn--full"
              type="button"
              :aria-label="fullScreen ? 'Exit full screen' : 'Full screen'"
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
              aria-label="Close"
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
          class="runtime-placeholder"
          role="tabpanel"
          aria-label="Logs"
        >
          <span class="runtime-placeholder__eyebrow">Roadmap v0.3</span>
          <h2>Better Logs arrive in v0.3</h2>
          <p>
            This drawer tab is reserved for the upgraded logs workspace: source selection,
            live tail, search, time range, line cap, timestamp display, wrapping, and download.
          </p>
          <p class="runtime-placeholder__note">
            Basic log streaming APIs remain separate from this placeholder; the richer toolbar
            behavior lands with the Terminal and Better Logs milestone.
          </p>
        </section>

        <section
          v-else-if="activeTab === 'terminal'"
          class="runtime-placeholder"
          role="tabpanel"
          aria-label="Terminal"
        >
          <span class="runtime-placeholder__eyebrow">Roadmap v0.3</span>
          <h2>Terminal arrives in v0.3</h2>
          <p>
            Browser terminal sessions will add task/container selection, shell or command
            selection, resize, keepalive, clear no-shell errors, and terminal audit records.
          </p>
          <p class="runtime-placeholder__note">
            Terminal access is admin-gated and terminal contents must not be logged or stored.
          </p>
        </section>

        <section
          v-else
          class="runtime-inspect"
          role="tabpanel"
          aria-label="Inspect JSON"
        >
          <div class="runtime-toolbar inspect-toolbar">
            <span class="inspect-target">
              inspect
              <strong>{{ targetLabel(targetType) }}</strong>
            </span>
            <div
              class="seg seg-sm"
              role="group"
              aria-label="JSON format"
            >
              <button
                class="seg-btn"
                :class="{ on: pretty }"
                type="button"
                :aria-pressed="pretty"
                @click="pretty = true"
              >
                Pretty
              </button>
              <button
                class="seg-btn"
                :class="{ on: !pretty }"
                type="button"
                :aria-pressed="!pretty"
                @click="pretty = false"
              >
                Raw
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
              {{ copied ? 'Copied' : 'Copy JSON' }}
            </button>
          </div>

          <div
            class="json-view"
            :class="{ raw: !pretty }"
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
              Loading inspect data…
            </div>
            <div
              v-else-if="inspectError"
              class="runtime-state runtime-state--error"
            >
              {{ inspectError }}
            </div>
            <pre v-else-if="inspectText"><span
              v-for="(token, index) in inspectTokens"
              :key="index"
              :class="token.kind !== 'plain' ? `json-token json-token--${token.kind}` : undefined"
            >{{ token.text }}</span></pre>
            <div
              v-else
              class="runtime-state"
            >
              No inspect data available.
            </div>
          </div>
        </section>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>

<style scoped>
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

.runtime-placeholder {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  justify-content: center;
  gap: var(--space-3);
  padding: var(--space-8);
  background: var(--term-bg);
  color: var(--term-fg);
}

.runtime-placeholder__eyebrow {
  color: var(--primary);
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  font-weight: var(--weight-semibold);
  letter-spacing: var(--tracking-caps-tight);
  text-transform: uppercase;
}

.runtime-placeholder h2 {
  margin: 0;
  color: var(--fg);
  font-size: var(--text-2xl);
  font-weight: var(--weight-semibold);
}

.runtime-placeholder p {
  max-width: 620px;
  margin: 0;
  color: var(--fg-subtle);
  font-size: var(--text-sm);
  line-height: 1.7;
}

.runtime-placeholder__note {
  color: var(--fg-faint) !important;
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
