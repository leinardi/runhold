<script setup lang="ts">
import { ref, watch, nextTick, onUnmounted } from 'vue'
import { ScrollText } from '@lucide/vue'
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { startContainerLogStream, stopLogStream, subscribeLogStream } from '@/api/logs'

const props = defineProps<{
  open: boolean
  containerId: string
  containerName: string
}>()

const emit = defineEmits<{
  close: []
}>()

const lines = ref<string[]>([])
const error = ref<string | null>(null)
const isLoading = ref(false)
const logBodyEl = ref<HTMLElement | null>(null)

let streamId: string | null = null
let unsubscribe: (() => void) | null = null

async function start() {
  if (streamId) return
  lines.value = []
  error.value = null
  isLoading.value = true
  try {
    const res = await startContainerLogStream(props.containerId)
    streamId = res.streamId
    unsubscribe = subscribeLogStream(
      streamId,
      (newLines) => {
        for (const l of newLines) lines.value.push(l.line)
        void scrollToBottom()
      },
      () => {
        streamId = null
      },
    )
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Failed to start log stream'
  } finally {
    isLoading.value = false
  }
}

async function stop() {
  unsubscribe?.()
  unsubscribe = null
  if (streamId) {
    const id = streamId
    streamId = null
    try {
      await stopLogStream(id)
    } catch {
      // best-effort stop; ignore errors on close
    }
  }
}

async function scrollToBottom() {
  await nextTick()
  if (logBodyEl.value) {
    logBodyEl.value.scrollTop = logBodyEl.value.scrollHeight
  }
}

watch(
  () => props.open,
  (val) => {
    if (val) {
      void start()
    } else {
      void stop()
    }
  },
)

onUnmounted(() => {
  void stop()
})
</script>

<template>
  <Sheet
    :open="open"
    @update:open="(v) => !v && emit('close')"
  >
    <SheetContent
      side="right"
      class="w-[520px] max-w-[100vw] flex flex-col p-0 gap-0"
    >
      <SheetHeader class="px-5 py-4 border-b border-[var(--border-subtle)] flex-row items-center gap-3">
        <ScrollText
          :size="16"
          :stroke-width="1.75"
          class="text-[var(--fg-muted)] shrink-0"
          aria-hidden="true"
        />
        <SheetTitle class="text-base font-semibold truncate flex-1">
          Logs — {{ containerName }}
        </SheetTitle>
      </SheetHeader>

      <div
        ref="logBodyEl"
        class="logs-body"
        role="log"
        aria-live="polite"
        aria-label="Container log output"
      >
        <div
          v-if="isLoading"
          class="logs-msg"
        >
          Connecting…
        </div>
        <div
          v-else-if="error"
          class="logs-msg logs-msg--error"
        >
          {{ error }}
        </div>
        <template v-else>
          <div
            v-for="(line, idx) in lines"
            :key="idx"
            class="logs-line"
          >
            {{ line }}
          </div>
          <div
            v-if="lines.length === 0"
            class="logs-msg"
          >
            No output yet…
          </div>
        </template>
      </div>
    </SheetContent>
  </Sheet>
</template>

<style scoped>
.logs-body {
  flex: 1;
  overflow-y: auto;
  background: var(--term-bg, var(--bg-void));
  padding: var(--space-4) var(--space-5);
  display: flex;
  flex-direction: column;
  gap: 1px;
}

.logs-line {
  font-family: var(--font-mono);
  font-size: 12px;
  color: var(--term-fg, var(--fg));
  white-space: pre-wrap;
  word-break: break-all;
  line-height: 1.6;
}

.logs-msg {
  font-family: var(--font-mono);
  font-size: 12px;
  color: var(--fg-muted);
}

.logs-msg--error {
  color: var(--danger);
}
</style>
