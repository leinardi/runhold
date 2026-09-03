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
  ControllerStatusPopover — what the topbar's health dot means, in the five facts that produced it.

  It answers the question the dot raises and stops there. It deliberately does not restate which
  agents are offline (navigation.md): that is the Nodes page's answer, and repeating a per-agent
  list here would make the popover a second, worse inventory that goes stale on its own.
-->

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

import { useConnectionState } from '@/composables/useConnectionState'
import { controllerStatus } from '@/composables/useControllerProbe'
import { useRelativeTime } from '@/composables/useTimeFormat'
import RetryCountdown from './RetryCountdown.vue'

defineProps<{
  // The freshness the refresh button already shows. Passed in rather than recomputed so the two
  // cannot disagree about how old the data on screen is.
  freshness: string
}>()

const { t } = useI18n()
const {
  connectionState,
  streamConnected,
  isReconnecting,
  lastHeartbeatAt,
  retryAt,
  retryAttempt,
} = useConnectionState()

// The probe's own last answer, not a second poll of the same endpoint. Two pollers would produce
// two answers on two intervals, and the popover would eventually contradict the dot it was opened
// from — a green "Connected" above a panel saying the database is not answering.
const status = controllerStatus

const heartbeatAgo = useRelativeTime(() => lastHeartbeatAt.value)

const dbLabel = computed(() => {
  const db = status.value?.db
  if (!db) return t('shell.topbar.status.unknown')
  if (!db.ok) {
    return t('shell.topbar.status.dbDown', {
      error: db.error ?? t('shell.topbar.status.unknown'),
    })
  }
  if (db.latencyMs === undefined) return t('shell.topbar.status.dbOk')

  return t('shell.topbar.status.dbOkLatency', { ms: db.latencyMs.toFixed(1) })
})

// Uptime in the largest unit that still says something: seconds for a controller that just came
// up, hours for one that has been running all week.
const uptime = computed(() => {
  const seconds = status.value?.uptimeSeconds
  if (seconds === undefined) return t('shell.topbar.status.unknown')
  if (seconds < 60) return t('shell.topbar.status.uptimeSeconds', { n: seconds })

  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return t('shell.topbar.status.uptimeMinutes', { n: minutes })

  const hours = Math.floor(minutes / 60)
  if (hours < 24) return t('shell.topbar.status.uptimeHours', { n: hours })

  return t('shell.topbar.status.uptimeDays', { n: Math.floor(hours / 24) })
})

const sinks = computed(() => status.value?.auditSinks ?? [])
const failingSinks = computed(() => sinks.value.filter(sink => !sink.healthy))

const sinkLabel = computed(() => {
  if (sinks.value.length === 0) return t('shell.topbar.status.sinksNone')
  if (failingSinks.value.length === 0) {
    return t('shell.topbar.status.sinksHealthy', { n: sinks.value.length })
  }

  return t('shell.topbar.status.sinksFailing', {
    targets: failingSinks.value.map(sink => sink.type).join(', '),
  })
})

// The stream's own state, not the console's: the popover exists to separate them, since a paused
// stream and an unreachable controller look the same from the outside and are not the same problem.
const streamLabel = computed(() => {
  if (isReconnecting.value) return t('shell.topbar.status.streamReconnecting')
  if (!streamConnected.value) return t('shell.topbar.status.streamDown')

  return t('shell.topbar.status.streamConnected')
})

const agents = computed(() => status.value?.agents ?? null)
const lastScan = useRelativeTime(() => {
  const finished = status.value?.lastScan?.finishedAt

  return finished ? new Date(finished).getTime() : null
})
</script>

<template>
  <div class="ctrl-pop">
    <section class="ctrl-pop__section">
      <h3 class="ctrl-pop__head">
        {{ t('shell.topbar.status.readiness') }}
      </h3>
      <dl class="ctrl-pop__rows">
        <dt>{{ t('shell.topbar.status.database') }}</dt>
        <dd :class="{ 'ctrl-pop__bad': status?.db.ok === false }">
          {{ dbLabel }}
        </dd>
        <dt>{{ t('shell.topbar.status.version') }}</dt>
        <dd class="mono">
          {{ status?.version ?? t('shell.topbar.status.unknown') }}
        </dd>
        <dt>{{ t('shell.topbar.status.uptime') }}</dt>
        <dd>{{ uptime }}</dd>
        <dt>{{ t('shell.topbar.status.auditSinks') }}</dt>
        <dd :class="{ 'ctrl-pop__bad': failingSinks.length > 0 }">
          {{ sinkLabel }}
        </dd>
      </dl>
    </section>

    <section class="ctrl-pop__section">
      <h3 class="ctrl-pop__head">
        {{ t('shell.topbar.status.eventStream') }}
      </h3>
      <dl class="ctrl-pop__rows">
        <dt>{{ t('shell.topbar.status.state') }}</dt>
        <dd :class="{ 'ctrl-pop__warn': connectionState === 'degraded' }">
          {{ streamLabel }}
        </dd>
        <dt>{{ t('shell.topbar.status.lastHeartbeat') }}</dt>
        <dd>{{ heartbeatAgo ?? t('shell.topbar.status.never') }}</dd>
      </dl>
      <RetryCountdown
        v-if="retryAt !== null"
        :retry-at="retryAt"
        :attempt="retryAttempt"
      />
    </section>

    <section class="ctrl-pop__section">
      <h3 class="ctrl-pop__head">
        {{ t('shell.topbar.status.cachedData') }}
      </h3>
      <p class="ctrl-pop__line">
        {{ t('shell.topbar.status.updated', { freshness }) }}
      </p>
    </section>

    <!-- Counts only. Which agent is offline is the Nodes page's answer, and a second list here
         would go stale on its own and disagree with it. -->
    <section class="ctrl-pop__section">
      <h3 class="ctrl-pop__head">
        {{ t('shell.topbar.status.agents') }}
      </h3>
      <p
        v-if="agents"
        class="ctrl-pop__line"
      >
        {{ t('shell.topbar.status.agentCounts', {
          online: agents.online,
          degraded: agents.degraded,
          offline: agents.offline,
          total: agents.total,
        }) }}
      </p>
      <p
        v-else
        class="ctrl-pop__line ctrl-pop__muted"
      >
        {{ t('shell.topbar.status.agentsUnknown') }}
      </p>
    </section>

    <section class="ctrl-pop__section">
      <h3 class="ctrl-pop__head">
        {{ t('shell.topbar.status.lastScan') }}
      </h3>
      <p class="ctrl-pop__line">
        <template v-if="status?.lastScan">
          {{ t('shell.topbar.status.lastScanLine', {
            status: status.lastScan.status,
            when: lastScan ?? t('shell.topbar.status.unknown'),
          }) }}
        </template>
        <span
          v-else
          class="ctrl-pop__muted"
        >{{ t('shell.topbar.status.lastScanNever') }}</span>
      </p>
    </section>
  </div>
</template>

<style scoped>
.ctrl-pop {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  min-width: 260px;
}

.ctrl-pop__section {
  display: flex;
  flex-direction: column;
  gap: var(--space-1-5);
}

.ctrl-pop__head {
  margin: 0;
  font-family: var(--font-cond);
  font-size: var(--text-micro);
  font-weight: var(--weight-semibold);
  letter-spacing: var(--tracking-caps-tight);
  text-transform: uppercase;
  color: var(--fg-faint);
}

.ctrl-pop__rows {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: var(--space-1) var(--space-3);
  margin: 0;
  font-size: var(--text-caption);
}

.ctrl-pop__rows dt {
  color: var(--fg-muted);
}

.ctrl-pop__rows dd {
  margin: 0;
  color: var(--fg);
  text-align: right;
}

.ctrl-pop__line {
  margin: 0;
  font-size: var(--text-caption);
  color: var(--fg);
}

.ctrl-pop__muted {
  color: var(--fg-muted);
}

.ctrl-pop__bad {
  color: var(--danger);
}

.ctrl-pop__warn {
  color: var(--warn);
}

.mono {
  font-family: var(--font-mono);
}
</style>
