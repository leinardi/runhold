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
import { useI18n } from 'vue-i18n'
import { List } from '@lucide/vue'
import type { LogLine } from '@/api/logs'
import RangePicker from '@/components/RangePicker.vue'
import SearchInput from '@/components/SearchInput.vue'
import type { DateRangeValue } from '@/lib/pickers'
import { saveFile } from '@/lib/download'
import { ALL_LOG_SOURCES, type LogSource } from '@/composables/useLogSources'
import { plainLogText } from '@/composables/useLogLineFormat'
import type { ShownLogLine } from '@/composables/useLogsDisplay'
import type { LogsOrder } from '@/composables/useLogsOrder'
import LogsBody from '@/components/runtime/LogsBody.vue'
import LogsOrderToggle from '@/components/runtime/LogsOrderToggle.vue'
import LogsDisplayMenu from '@/components/runtime/LogsDisplayMenu.vue'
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
  // Capped, searched and in the order they are shown.
  shownLogLines: ShownLogLine[]
  // Task prefix, timestamp and stream: what a line shows before its own coloured text.
  formatLogLinePrefix: (line: LogLine) => string
  // What a download of the shown lines is saved as.
  downloadName: string
  // A stream with no time window (an agent's own logs) shows no range picker.
  showRange?: boolean
  // The bounded window the stream covers, named by an empty view; null for none or all time.
  logsRangeLabel?: string | null
  // The panel's committed range and preset. The picker reads them only when it mounts, which is
  // every return to this tab: without them it would show its default while the stream kept
  // another range. Null and null is all time.
  logsRange?: DateRangeValue | null
  logsRangePreset?: string | null
  // The stream follows with no end, so an empty view may promise new lines.
  logsFollowsOpen?: boolean
  // A service's tasks, for the source selector; a target with none never shows it.
  sources?: LogSource[]
  sourcesLoading?: boolean
  sourcesError?: string | null
  showSourceSelector?: boolean
}>(), {
  showRange: true,
  logsRangeLabel: null,
  logsRange: null,
  logsRangePreset: '15m',
  logsFollowsOpen: false,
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
const logsOrder = defineModel<LogsOrder>('logsOrder', { required: true })

const emit = defineEmits<{
  toggleLive: []
  rangeChange: [value: DateRangeValue | null, presetKey: string | null]
  retrySources: []
}>()

const { t } = useI18n()

// The lines as shown — search applied, in the shown order, prefix and timestamps as displayed,
// escapes removed — saved as a text file. This is the same prefix and plain text formatLogLine joins for the search.
function downloadLogs() {
  const text = props.shownLogLines.map(({ line }) => `${props.formatLogLinePrefix(line)}${plainLogText(line)}`).join('\n')
  saveFile(new Blob([text], { type: 'text/plain' }), props.downloadName)
}
</script>

<template>
  <section
    class="runtime-logs"
    role="tabpanel"
    :aria-label="t('drawer.logs.sectionAriaLabel')"
  >
    <!-- The toolbar's order: task, search, live tail, sort order, range, UTC, line cap, then the display
         options menu. -->
    <div class="runtime-toolbar logs-toolbar">
      <LogsSourceSelect
        v-model="logsSource"
        :sources="sources"
        :loading="sourcesLoading"
        :error="sourcesError"
        :show-selector="showSourceSelector"
        @retry="emit('retrySources')"
      />

      <SearchInput
        v-model="logsSearch"
        :placeholder="t('drawer.logs.search')"
        size="fill"
      />

      <button
        class="logs-toggle logs-live"
        :class="{ on: logsLive }"
        type="button"
        :aria-pressed="logsLive"
        :title="t('drawer.logs.liveTailTitle')"
        @click="emit('toggleLive')"
      >
        <span
          class="logs-led"
          :class="{ pulse: logsLive }"
          aria-hidden="true"
        />
        {{ t('drawer.logs.liveTail') }}
      </button>

      <LogsOrderToggle v-model="logsOrder" />

      <!-- A stream with a time window is stamped by the engine, in UTC; an agent's own lines carry
           the agent's clock, so the badge goes with the range picker. -->
      <template v-if="showRange">
        <div class="logs-range">
          <RangePicker
            :model-value="logsRange"
            :default-preset="logsRangePreset ?? undefined"
            trigger-class="logs-rangepick"
            :presets="['15m', '1h', '6h', '24h', '7d']"
            not-after-now
            :minute-step="1"
            @change="(value, presetKey) => emit('rangeChange', value, presetKey)"
          />
        </div>
        <span
          class="tz-badge"
          :title="t('drawer.logs.utcTitle')"
        >{{ t('common.utc') }}</span>
      </template>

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

      <LogsDisplayMenu
        v-model:show-timestamps="logsShowTimestamps"
        v-model:wrap="logsWrap"
        :can-download="shownLogLines.length > 0"
        @download="downloadLogs"
      />
    </div>

    <LogsBody
      :lines="shownLogLines"
      :newest-first="logsOrder === 'newest'"
      :live="logsLive"
      :wrap="logsWrap"
      :searching="!!logsSearch.trim()"
      :highlight="logsSearch"
      :stream-header="logsStreamHeader"
      :truncated="logsTruncated"
      :truncated-note="logsTruncatedNote"
      :loading="logsLoading"
      :error="logsError"
      :ended="logsEnded"
      :end-code="logsEndCode"
      :end-message="logsEndMessage"
      :end-reason="logsEndReason"
      :format-log-line-prefix="formatLogLinePrefix"
      :range-label="logsRangeLabel"
      :follows-open="logsFollowsOpen"
    />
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

/* Live tail on is the kit's green: a stream that is running, not a selected option. */
.logs-live.on {
  border-color: var(--ok-border);
  background: var(--ok-bg);
  color: var(--ok-fg);
}

.logs-led {
  width: var(--space-1-5);
  height: var(--space-1-5);
  border-radius: var(--radius-full);
  background: currentColor;
  box-shadow: 0 0 0 var(--space-1) color-mix(in oklch, currentColor 18%, transparent);
}

/* The LED pulses in the ok hue through the shared .pulse (badges.css dlpulse), which reads it from
   currentColor. */
.logs-live.on .logs-led {
  color: var(--ok);
}

.logs-range {
  position: relative;
  display: inline-flex;
  align-items: center;
  flex: none;
  gap: var(--space-1);
}
</style>
