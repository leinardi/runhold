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
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  AlertCircle,
  Clock,
  Download,
  List,
  Loader2,
  WrapText,
} from '@lucide/vue'
import type { LogLine } from '@/api/logs'
import RangePicker from '@/components/RangePicker.vue'
import SearchInput from '@/components/SearchInput.vue'
import type { DateRangeValue } from '@/lib/pickers'
import { ALL_LOG_SOURCES, type LogSource } from '@/composables/useLogSources'
import LogsSourceSelect from '@/components/runtime/LogsSourceSelect.vue'

// The logs tab renders what the panel body holds. The stream, its lines and every control live in
// RuntimePanel, because this tab is mounted only while it is showing and the operator's source,
// range, line cap, timestamps, wrap and search must survive a switch to another tab and back.
const props = withDefaults(defineProps<{
  logsLive: boolean
  logsLoading: boolean
  logsError: string | null
  logsEnded: boolean
  logsEndCode: string | null
  logsEndMessage: string | null
  logsEndReason: string | null
  logsStreamHeader: string
  logsTruncated: boolean
  // What the truncation note says, which depends on where the lines come from.
  logsTruncatedNote: string
  logsCapLabel: string
  filteredLogLines: LogLine[]
  formatLogLine: (line: LogLine) => string
  // What a download of the shown lines is saved as.
  downloadName: string
  // A stream with no time window (an agent's own logs) shows no range picker.
  showRange?: boolean
  // A service's tasks, for the source selector; a target with none never shows it.
  sources?: LogSource[]
  sourcesLoading?: boolean
  sourcesError?: string | null
  showSourceSelector?: boolean
}>(), {
  showRange: true,
  sources: () => [],
  sourcesLoading: false,
  sourcesError: null,
  showSourceSelector: false,
})

const logsSource = defineModel<string>('logsSource', { default: ALL_LOG_SOURCES })

const logsLineCap = defineModel<string>('logsLineCap', { required: true })
const logsShowTimestamps = defineModel<boolean>('logsShowTimestamps', { required: true })
const logsWrap = defineModel<boolean>('logsWrap', { required: true })
const logsSearch = defineModel<string>('logsSearch', { required: true })

const emit = defineEmits<{
  toggleLive: []
  rangeChange: [value: DateRangeValue | null, presetKey: string | null]
  retrySources: []
}>()

const { t } = useI18n()

// A stream that ended on something other than running out of lines, and what to say about it. The
// agent's own stream can also be refused (too many readers) or dropped for falling behind. An
// unsupported stream is one of these too: a service's node can refuse its logging driver after
// lines have already arrived, and those lines stay on screen above the reason.
const endFailure = computed<string | null>(() => {
  if (props.logsEndReason === 'unsupported') return unsupportedText()
  if (props.logsEndReason === 'error') return props.logsEndMessage || t('drawer.logs.streamError')
  if (props.logsEndCode === 'too_many_streams') return t('drawer.logs.tooManyStreams')
  if (props.logsEndReason === 'overflow') return t('drawer.logs.overflow')
  if (props.logsEndReason === 'expired') return t('drawer.logs.expired')
  return null
})

// The lines as shown — search applied, prefix and timestamps as displayed — saved as a text file.
function downloadLogs() {
  const text = props.filteredLogLines.map(props.formatLogLine).join('\n')
  const url = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
  const link = document.createElement('a')
  link.href = url
  link.download = props.downloadName
  link.click()
  URL.revokeObjectURL(url)
}

function unsupportedText(): string {
  if (props.logsEndCode === 'service_logs_unsupported') return t('drawer.logs.serviceLogsUnsupported')
  return props.logsEndMessage || t('drawer.logs.driverUnsupported')
}
</script>

<template>
  <section
    class="runtime-logs"
    role="tabpanel"
    :aria-label="t('drawer.logs.sectionAriaLabel')"
  >
    <div class="runtime-toolbar logs-toolbar">
      <LogsSourceSelect
        v-model="logsSource"
        :sources="sources"
        :loading="sourcesLoading"
        :error="sourcesError"
        :show-selector="showSourceSelector"
        @retry="emit('retrySources')"
      />

      <button
        class="logs-toggle"
        :class="{ on: logsLive }"
        type="button"
        :aria-pressed="logsLive"
        :title="t('drawer.logs.liveTailTitle')"
        @click="emit('toggleLive')"
      >
        <span
          class="logs-led"
          aria-hidden="true"
        />
        {{ t('drawer.logs.liveTail') }}
      </button>

      <div
        v-if="showRange"
        class="logs-range"
      >
        <RangePicker
          default-preset="15m"
          trigger-class="logs-rangepick"
          :presets="['15m', '1h', '6h', '24h', '7d']"
          :max="new Date()"
          :minute-step="1"
          @change="(value, presetKey) => emit('rangeChange', value, presetKey)"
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
        size="compact"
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
        <span class="mg subtle">{{ logsTruncatedNote }}</span>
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
        v-else-if="endFailure && !filteredLogLines.length"
        class="runtime-state runtime-state--error logs-empty"
      >
        <AlertCircle
          :size="15"
          aria-hidden="true"
        />
        {{ endFailure }}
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
          v-if="logsEnded && endFailure"
          class="ln"
        >
          <span class="mg runtime-state--error">{{ endFailure }}</span>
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
</template>

<style scoped src="./runtimeTab.css"></style>

<style scoped>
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

/* The toolbar wraps whole controls on a narrow panel; a toggle's own label never breaks inside it. */
.logs-toggle {
  white-space: nowrap;
}

.logs-toggle.on {
  border-color: var(--primary-border);
  background: var(--primary-bg);
  color: var(--primary);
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

.logs-range {
  position: relative;
  display: inline-flex;
  align-items: center;
  flex: none;
  gap: var(--space-1);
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
</style>
