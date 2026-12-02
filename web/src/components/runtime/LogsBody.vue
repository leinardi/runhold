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

<!--
  LogsBody — the Logs tab's scrolling view: the stream header, the lines, and whatever stands in for
  them (starting, an error, no matches, waiting) or follows them (the stream's end).
-->
<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertCircle, Loader2 } from '@lucide/vue'
import type { LogLine } from '@/api/logs'
import type { ShownLogLine } from '@/composables/useLogsDisplay'
import { useLogScrollPin } from '@/composables/useLogScrollPin'
import AnsiText from '@/components/runtime/AnsiText.vue'

const props = defineProps<{
  // In the order they are shown.
  lines: ShownLogLine[]
  // Newest first puts the live edge — the newest line, and the stream's end — at the top.
  newestFirst: boolean
  live: boolean
  wrap: boolean
  // Whether a search is narrowing the lines, so an empty view says "no matches" instead of waiting.
  searching: boolean
  // The search, marked where it matches each line's own text.
  highlight: string
  streamHeader: string
  truncated: boolean
  truncatedNote: string
  loading: boolean
  error: string | null
  ended: boolean
  endCode: string | null
  endMessage: string | null
  endReason: string | null
  // Task prefix, timestamp and stream: what a line shows before its own coloured text.
  formatLogLinePrefix: (line: LogLine) => string
  // The time window the stream was asked for, when it has one: an empty view names it, since a
  // quiet container is the usual reason, rather than reading as a stream still starting.
  rangeLabel?: string | null
  // The stream follows with no end, so new lines can still arrive. A bounded window or Live tail
  // off only delivers what it holds.
  followsOpen?: boolean
}>()

const { t } = useI18n()

const view = ref<HTMLElement | null>(null)

// What an empty view says before the stream ends. Nothing reports when the history has all
// arrived, so it claims only that no line has come yet, and promises new ones only when the stream
// follows without an end.
const emptyText = computed(() => {
  if (props.rangeLabel) {
    return props.followsOpen
      ? t('drawer.logs.noneYetInRangeFollowing', { range: props.rangeLabel })
      : t('drawer.logs.noneYetInRange', { range: props.rangeLabel })
  }

  return props.followsOpen ? t('drawer.logs.waiting') : t('drawer.logs.noneYet')
})

// The stream's end lands at the live edge like a line does. A restart is the moment it starts
// loading again.
useLogScrollPin(view, {
  live: () => props.live,
  newest: () => `${(props.newestFirst ? props.lines[0] : props.lines.at(-1))?.seq ?? ''}|${props.ended}`,
  restart: () => props.loading,
  edge: () => (props.newestFirst ? 'top' : 'bottom'),
})

// A stream that ended on something other than running out of lines, and what to say about it. The
// agent's own stream can also be refused (too many readers) or dropped for falling behind. An
// unsupported stream is one of these too: a service's node can refuse its logging driver after
// lines have already arrived, and those lines stay on screen with the reason at their live edge.
const endFailure = computed<string | null>(() => {
  if (props.endReason === 'unsupported') return unsupportedText()
  if (props.endReason === 'error') return props.endMessage || t('drawer.logs.streamError')
  if (props.endCode === 'too_many_streams') return t('drawer.logs.tooManyStreams')
  if (props.endReason === 'overflow') return t('drawer.logs.overflow')
  if (props.endReason === 'expired') return t('drawer.logs.expired')
  return null
})

// What stands at the live edge once the stream has ended: its failure, or that it simply ended.
const endLine = computed(() => {
  if (!props.ended) return null

  return endFailure.value
    ? { text: endFailure.value, tone: 'runtime-state--error' }
    : { text: t('drawer.logs.ended'), tone: 'subtle' }
})

function unsupportedText(): string {
  if (props.endCode === 'service_logs_unsupported') return t('drawer.logs.serviceLogsUnsupported')
  return props.endMessage || t('drawer.logs.driverUnsupported')
}
</script>

<template>
  <!-- Focusable, so the keys that scroll it reach it — and reach the live-edge pin with them. -->
  <div
    ref="view"
    class="logs-view"
    :class="{ wrap }"
    tabindex="0"
  >
    <div class="ln">
      <span class="mg subtle">
        {{ streamHeader }}
      </span>
    </div>
    <div
      v-if="truncated"
      class="ln"
    >
      <span class="mg subtle">{{ truncatedNote }}</span>
    </div>
    <div
      v-if="loading"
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
      v-else-if="error"
      class="runtime-state runtime-state--error logs-empty"
    >
      {{ error }}
    </div>
    <div
      v-else-if="endFailure && !lines.length"
      class="runtime-state runtime-state--error logs-empty"
    >
      <AlertCircle
        :size="15"
        aria-hidden="true"
      />
      {{ endFailure }}
    </div>
    <template v-else-if="lines.length">
      <div
        v-if="endLine && newestFirst"
        class="ln"
      >
        <span
          class="mg"
          :class="endLine.tone"
        >{{ endLine.text }}</span>
      </div>
      <div
        v-for="shown in lines"
        :key="shown.seq"
        class="ln"
      >
        <!-- The prefix goes through the highlight with the line (QA-117): the search keeps a line for
             a match in its timestamp, stream or task prefix too, and a kept line must show why. -->
        <AnsiText
          :text="formatLogLinePrefix(shown.line) + shown.line.line"
          :highlight="highlight"
        />
      </div>
      <div
        v-if="endLine && !newestFirst"
        class="ln"
      >
        <span
          class="mg"
          :class="endLine.tone"
        >{{ endLine.text }}</span>
      </div>
    </template>
    <div
      v-else-if="searching"
      class="runtime-state logs-empty"
    >
      {{ t('drawer.logs.noMatches') }}
    </div>
    <!-- A clean end with nothing to show: the window held no lines, and nothing more is coming. -->
    <div
      v-else-if="ended"
      class="runtime-state logs-empty"
    >
      {{ t('drawer.logs.endedEmpty') }}
    </div>
    <div
      v-else
      class="runtime-state logs-empty"
    >
      {{ emptyText }}
    </div>
  </div>
</template>

<style scoped src="./runtimeTab.css"></style>

<style scoped>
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

.logs-view:focus-visible {
  outline: var(--space-0-5) solid var(--ring);
  outline-offset: calc(-1 * var(--space-0-5));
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
</style>
