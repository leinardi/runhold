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
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Info, LogOut, SquareTerminal } from '@lucide/vue'
import { RouterLink } from 'vue-router'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { useSession } from '@/composables/useSession'
import { useToast } from '@/composables/useToast'
import EmptyState from '@/components/EmptyState.vue'
import { Button } from '@/components/ui/button'
import TerminalEndDialog from '@/components/confirm/TerminalEndDialog.vue'
import NodeChip from '@/components/NodeChip.vue'
import RelTime from '@/components/RelTime.vue'
import TableScrollWrap from '@/components/TableScrollWrap.vue'
import { listTerminalSessions, terminalSessionKeys, type TerminalSession } from '@/api/terminal'
import { endTerminalSession } from '@/api/mutations'
import { errorMessage } from '@/api/errors'

const { t } = useI18n()
const queryClient = useQueryClient()
const toast = useToast()
const { isAdmin } = useSession()

// Only while the section is open, and never for a viewer: both terminal endpoints are admin-only,
// so a viewer's request would 403 and read as a broken section rather than as a role. The page
// mounts this component only while the section is showing, so gating on the role alone keeps the
// query to the open section. The event stream invalidates this key whenever a session changes
// anywhere (useEventStream).
const {
  data: terminalSessions,
  isError: terminalSessionsError,
} = useQuery({
  queryKey: terminalSessionKeys.list(),
  queryFn: ({ signal }) => listTerminalSessions(signal),
  enabled: isAdmin,
})

const endTarget = ref<TerminalSession | null>(null)

// The session whose end is in flight, not a page-wide flag: one confirm must not disable the End
// button of every other row.
const endingSessionId = ref<string | null>(null)

// Sessions this section ended, as they looked when End was pressed. The API lists only running
// sessions, so without these the row would vanish on the refetch that follows and the operator
// would be left wondering whether End did anything. They live as long as the section is mounted.
const endedSessions = ref(new Map<string, TerminalSession>())

// A snapshot replaces any live row with the same ID, so a refetch that still reports the session
// as ending never shows it twice.
const rows = computed(() => [
  ...(terminalSessions.value?.items ?? []).filter((session) => !endedSessions.value.has(session.sessionId)),
  ...endedSessions.value.values(),
])

// What a row calls its container: the name, or the short ID when the container has none.
function containerLabel(session: TerminalSession): string {
  return session.containerName || session.containerId.slice(0, 12)
}

function terminalStateLabel(state: TerminalSession['state']): string {
  switch (state) {
    case 'starting': return t('settings.terminal.stateStarting')
    case 'attached': return t('settings.terminal.stateAttached')
    case 'detached': return t('settings.terminal.stateDetached')
    case 'ending': return t('settings.terminal.stateEnding')
    default: return state
  }
}

// Detached is neutral, not a warning: a session nobody is attached to is the normal resting state
// of a resumable session, not a fault.
function terminalStateTone(state: TerminalSession['state']): string {
  switch (state) {
    case 'attached': return 'ok'
    case 'starting': return 'info'
    case 'ending': return 'warn'
    default: return 'neutral'
  }
}

async function confirmEndTerminalSession() {
  const target = endTarget.value
  if (!target) return

  // Closed before the request, like the drawer's End: the confirm has been given, and the outcome
  // is reported by a toast rather than by a dialog left hanging over the table.
  endTarget.value = null
  endingSessionId.value = target.sessionId

  try {
    await endTerminalSession(target.sessionId)
    endedSessions.value.set(target.sessionId, target)
    toast.success(t('toast.terminalSessionEnded'), {
      actionLabel: t('common.action.viewInActivity'),
      actionTo: '/activity',
    })
  }
  catch (err) {
    toast.error(errorMessage(err, t('toast.terminalSessionEndFailed')))
  }
  finally {
    endingSessionId.value = null
    // Refetched either way: a 404 means it was already gone, and the list is what says so.
    void queryClient.invalidateQueries({ queryKey: terminalSessionKeys.all })
  }
}
</script>

<template>
  <div class="card-b">
    <div class="set-sechead">
      <div>
        <div class="h">
          {{ t('settings.page.sections.terminal') }}
        </div>
        <div class="d">
          {{ t('settings.terminal.desc') }}
        </div>
      </div>
    </div>
    <p class="set-help term-policy-note">
      {{ t('settings.terminal.policyNote') }}
    </p>
    <EmptyState
      v-if="!isAdmin"
      variant="plain"
      :heading="t('settings.terminal.adminOnly')"
      :body="t('settings.terminal.adminOnlyBody')"
    >
      <template #icon>
        <SquareTerminal :size="20" />
      </template>
    </EmptyState>
    <div
      v-else-if="terminalSessionsError"
      class="set-error"
    >
      {{ t('settings.terminal.loadError') }}
    </div>
    <TableScrollWrap v-else-if="rows.length">
      <table class="tbl flip">
        <thead>
          <tr>
            <th>{{ t('settings.terminal.tableContainer') }}</th>
            <th>{{ t('settings.terminal.tableNode') }}</th>
            <th>{{ t('settings.terminal.tableOwner') }}</th>
            <th>{{ t('settings.terminal.tableShell') }}</th>
            <th>{{ t('settings.terminal.tableState') }}</th>
            <th>{{ t('settings.terminal.tableStarted') }}</th>
            <th>{{ t('settings.terminal.tableLastInput') }}</th>
            <th class="col-actions">
              {{ t('settings.terminal.tableActions') }}
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="session in rows"
            :key="session.sessionId"
          >
            <th
              scope="row"
              class="rowhead"
            >
              <RouterLink :to="`/containers/${session.containerId}`">
                {{ containerLabel(session) }}
              </RouterLink>
            </th>
            <td :data-label="t('settings.terminal.tableNode')">
              <!-- Falls back to the node ID: a hostname the inventory has not resolved is
                   still better named by the node than left blank. -->
              <NodeChip
                :node-id="session.nodeId"
                :fallback="session.nodeId"
              />
            </td>
            <td :data-label="t('settings.terminal.tableOwner')">
              {{ session.owner.actor }}
            </td>
            <td
              :data-label="t('settings.terminal.tableShell')"
              class="mono"
            >
              {{ session.shell || '—' }}
            </td>
            <td :data-label="t('settings.terminal.tableState')">
              <span
                v-if="endedSessions.has(session.sessionId)"
                class="pill danger"
              >
                <span
                  class="d"
                  aria-hidden="true"
                />
                {{ t('settings.terminal.stateEnded') }}
              </span>
              <span
                v-else
                class="pill"
                :class="terminalStateTone(session.state)"
              >
                <span
                  class="d"
                  aria-hidden="true"
                />
                {{ terminalStateLabel(session.state) }}
              </span>
            </td>
            <td :data-label="t('settings.terminal.tableStarted')">
              <RelTime :value="session.startedAt" />
            </td>
            <td :data-label="t('settings.terminal.tableLastInput')">
              <RelTime
                :value="session.lastInputAt"
                seconds
              />
            </td>
            <td
              :data-label="t('settings.terminal.tableActions')"
              class="col-actions"
            >
              <!-- No role check on the button: the whole table sits behind the admin
                   branch above, so a viewer never reaches this affordance. -->
              <span
                v-if="endedSessions.has(session.sessionId)"
                class="term-ended"
              >
                {{ t('settings.terminal.sessionEnded') }}
              </span>
              <Button
                v-else
                variant="danger"
                size="sm"
                :disabled="endingSessionId === session.sessionId"
                :aria-label="t('settings.terminal.endActionFor', { container: containerLabel(session) })"
                :title="t('settings.terminal.endActionFor', { container: containerLabel(session) })"
                @click="endTarget = session"
              >
                <LogOut
                  :size="13"
                  aria-hidden="true"
                />
                {{ t('settings.terminal.endAction') }}
              </Button>
            </td>
          </tr>
        </tbody>
      </table>
    </TableScrollWrap>
    <!-- Only once the list has actually arrived: "nothing is running" is an answer, not
         something to claim while the request is still in flight. -->
    <EmptyState
      v-else-if="terminalSessions"
      variant="plain"
      :heading="t('settings.terminal.empty')"
      :body="t('settings.terminal.emptyBody')"
    >
      <template #icon>
        <SquareTerminal :size="20" />
      </template>
    </EmptyState>
    <div class="scope set-note">
      <Info
        :size="14"
        aria-hidden="true"
      />
      <span>{{ t('settings.terminal.attachNote') }}</span>
    </div>
  </div>

  <TerminalEndDialog
    :open="!!endTarget"
    :container="endTarget ? containerLabel(endTarget) : undefined"
    @confirm="confirmEndTerminalSession"
    @cancel="endTarget = null"
  />
</template>

<style scoped src="./settingsSection.css"></style>

<style scoped>
/* The note that says where terminal policy actually lives. Full section width rather than the
   420px .set-help column, since it sits above a table rather than beside a control. */
.term-policy-note {
  max-width: none;
  margin: 0 0 var(--space-3);
}

/* Stands where the End button was: the session is over, and there is nothing left to act on. */
.term-ended {
  color: var(--fg-muted);
}
</style>
