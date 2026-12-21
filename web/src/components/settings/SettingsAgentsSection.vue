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
import { Info, KeyRound, Radio } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { Button } from '@/components/ui/button'
import AgentPill from '@/components/AgentPill.vue'
import AgentErrorButton from '@/components/settings/AgentErrorButton.vue'
import AgentRevokeDialog from '@/components/settings/AgentRevokeDialog.vue'
import CopyableId from '@/components/detail/CopyableId.vue'
import EmptyState from '@/components/EmptyState.vue'
import RelTime from '@/components/RelTime.vue'
import TableScrollWrap from '@/components/TableScrollWrap.vue'
import { useNodeNames } from '@/composables/useNodeNames'
import { useSession } from '@/composables/useSession'
import { formatUtcDate } from '@/composables/useTimeFormat'
import { useAgentRevoke } from '@/composables/useAgentRevoke'
import type { Agent } from '@/api/agents'

const props = defineProps<{
  agentsData: Agent[] | undefined
  // The agent build the controller expects (its own), or null before the controller has said.
  targetVersion?: string | null
}>()

const { t } = useI18n()
const { isAdmin } = useSession()
const { nameOf } = useNodeNames()
const { revokeTarget, revokingAgentId, revokeSteps, confirmRevoke } = useAgentRevoke()

// Keyed by enrolled agent, so this is the one list that can show an agent bound to no node: the
// Nodes page is keyed by node and has no row for it.
const agents = computed(() => props.agentsData ?? [])
const unboundCount = computed(() => agents.value.filter((agent) => !agent.nodeId).length)

// A build differs only when both sides are known. An agent that did not report one, or a controller
// status that has not arrived, is not evidence of a difference. Nothing here claims which build is
// newer: a version string does not say.
function buildDiffers(agent: Agent): boolean {
  const target = props.targetVersion
  return !!target && !!agent.version && agent.version !== target
}

const differingCount = computed(() => agents.value.filter(buildDiffers).length)

// Revoked is a fact of its own, not a status: the row keeps reporting the connection state it had
// (offline, since revoking ends the session), and this is what says the credential is gone.
function isRevoked(agent: Agent): boolean {
  return !!agent.revokedAt
}

const revokedCount = computed(() => agents.value.filter(isRevoked).length)

// Last error is a verbatim daemon or transport message of arbitrary length, so it opens into its
// own row rather than a tooltip, where it can be read whole and copied.
const openErrorFor = ref<string | null>(null)

function toggleError(agentId: string) {
  openErrorFor.value = openErrorFor.value === agentId ? null : agentId
}
</script>

<template>
  <div class="card-b">
    <div class="set-sechead">
      <div>
        <div class="h">
          {{ t('settings.page.sections.agents') }}
        </div>
        <div class="d">
          {{ t('settings.agents.desc') }}
          <template v-if="agentsData?.length">
            {{ targetVersion
              ? t('settings.agents.summaryWithTarget', { n: agents.length, version: targetVersion }, agents.length)
              : t('settings.agents.summary', { n: agents.length }, agents.length) }}
          </template>
        </div>
      </div>
    </div>
    <i18n-t
      keypath="settings.agents.help"
      tag="p"
      class="set-help agents-help"
    >
      <template #health>
        <b>{{ t('settings.agents.helpHealth') }}</b>
      </template>
      <template #nodes>
        <b>{{ t('settings.agents.helpNodes') }}</b>
      </template>
    </i18n-t>
    <template v-if="agentsData?.length">
      <div
        v-if="unboundCount > 0 || differingCount > 0 || revokedCount > 0"
        class="scope agents-callout"
      >
        <Info
          :size="14"
          aria-hidden="true"
        />
        <!-- Each sentence carries its own trailing space: the template drops the gap between blocks. -->
        <span>
          <template v-if="unboundCount > 0">
            <b>{{ t('settings.agents.unboundCount', unboundCount) }}</b>
            {{ t('settings.agents.unboundWhy') + ' ' }}
          </template>
          <template v-if="differingCount > 0">
            <b>{{ t('settings.agents.differingCount', differingCount) }}</b>
            {{ t('settings.agents.differingWhy') + ' ' }}
          </template>
          <template v-if="revokedCount > 0">
            <b>{{ t('settings.agents.revokedCount', revokedCount) }}</b>
            {{ t('settings.agents.revokedWhy') }}
          </template>
        </span>
      </div>
      <TableScrollWrap class="agents-tbl-wrap">
        <table class="tbl flip">
          <thead>
            <tr>
              <th>{{ t('settings.agents.tableHostname') }}</th>
              <th>{{ t('settings.agents.tableNode') }}</th>
              <th>{{ t('settings.agents.tableStatus') }}</th>
              <th>{{ t('settings.agents.tableBuild') }}</th>
              <th>{{ t('settings.agents.tableEnrolled') }}</th>
              <th>{{ t('settings.agents.tableSeen') }}</th>
              <th>{{ t('settings.agents.tableError') }}</th>
              <th
                v-if="isAdmin"
                class="col-actions"
              >
                {{ t('settings.agents.tableActions') }}
              </th>
            </tr>
          </thead>
          <tbody>
            <template
              v-for="agent in agents"
              :key="agent.agentId"
            >
              <tr>
                <th
                  scope="row"
                  class="rowhead mono"
                >
                  {{ agent.hostname }}
                </th>
                <td :data-label="t('settings.agents.tableNode')">
                  <!-- Absent, not blank: an unbound agent is a state to name, not a gap. -->
                  <span
                    v-if="agent.nodeId"
                    class="mono muted"
                    :title="agent.nodeId"
                  >{{ nameOf(agent.nodeId) ?? agent.nodeId.slice(0, 12) }}</span>
                  <span
                    v-else
                    class="pill warn not-bound"
                  >
                    <span class="d" />
                    {{ t('settings.agents.notBound') }}
                  </span>
                </td>
                <td
                  class="status-cell"
                  :data-label="t('settings.agents.tableStatus')"
                >
                  <!-- One box, so a phone's card keeps the two pills together beside the label. -->
                  <span>
                    <AgentPill :status="agent.status" />
                    <!-- Beside the connection status, never instead of it: the pill still answers
                         "is this host talking to the controller", and this answers "may it". -->
                    <span
                      v-if="isRevoked(agent)"
                      class="pill danger agent-revoked"
                      :title="t('settings.agents.revokedTitle')"
                    >
                      <span class="d" />
                      {{ t('settings.agents.revoked') }}
                    </span>
                  </span>
                </td>
                <td
                  class="build"
                  :data-label="t('settings.agents.tableBuild')"
                >
                  <span>
                    <span
                      class="mono muted"
                      :class="{ faint: !agent.version }"
                    >{{ agent.version ?? '—' }}</span>
                    <span
                      v-if="buildDiffers(agent)"
                      class="agent-skew"
                      :title="t('settings.agents.versionDiffersTitle', { version: targetVersion })"
                    >{{ t('settings.agents.versionDiffers') }}</span>
                  </span>
                </td>
                <td
                  class="faint when"
                  :data-label="t('settings.agents.tableEnrolled')"
                >
                  {{ formatUtcDate(agent.enrolledAt) }}
                </td>
                <td
                  class="faint when"
                  :data-label="t('settings.agents.tableSeen')"
                >
                  <RelTime
                    :value="agent.lastSeenAt"
                    seconds
                  />
                </td>
                <td
                  class="agent-err-cell"
                  :data-label="t('settings.agents.tableError')"
                >
                  <AgentErrorButton
                    v-if="agent.lastError"
                    :hostname="agent.hostname"
                    :error="agent.lastError"
                    :open="openErrorFor === agent.agentId"
                    @toggle="toggleError(agent.agentId)"
                  />
                  <span
                    v-else
                    class="faint"
                  >—</span>
                </td>
                <!-- No role check on the button itself: the column exists only for an admin, and
                     the endpoint refuses anyone else regardless. -->
                <td
                  v-if="isAdmin"
                  class="col-actions"
                  :data-label="t('settings.agents.tableActions')"
                >
                  <Button
                    v-if="!isRevoked(agent)"
                    variant="danger"
                    size="sm"
                    :disabled="revokingAgentId === agent.agentId"
                    :aria-label="t('settings.agents.revokeAction', { hostname: agent.hostname })"
                    :title="t('settings.agents.revokeAction', { hostname: agent.hostname })"
                    @click="revokeTarget = agent"
                  >
                    <KeyRound
                      :size="13"
                      aria-hidden="true"
                    />
                    {{ t('settings.agents.revokeButton') }}
                  </Button>
                  <!-- An already-revoked agent has nothing left to withdraw; when it was is the
                       useful answer in its place. -->
                  <i18n-t
                    v-else-if="agent.revokedAt"
                    keypath="settings.agents.revokedAt"
                    tag="span"
                    class="faint revoked-at"
                  >
                    <template #time>
                      <RelTime :value="agent.revokedAt" />
                    </template>
                  </i18n-t>
                </td>
              </tr>
              <tr
                v-if="openErrorFor === agent.agentId && agent.lastError"
                class="agent-err-row"
              >
                <td :colspan="isAdmin ? 8 : 7">
                  <div class="agent-err-full">
                    <div class="k">
                      {{ t('settings.agents.errorHeading') }}
                    </div>
                    <pre class="agent-err-pre">{{ agent.lastError }}</pre>
                    <CopyableId
                      :value="agent.lastError"
                      :what="t('settings.agents.errorWhat')"
                      icon-only
                    />
                  </div>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </TableScrollWrap>
      <div class="scope agents-callout">
        <Info
          :size="14"
          aria-hidden="true"
        />
        <span>{{ t('settings.agents.verbatimNote') }}</span>
      </div>
    </template>
    <EmptyState
      v-else
      variant="plain"
      :heading="t('settings.agents.empty')"
    >
      <template #icon>
        <Radio :size="20" />
      </template>
    </EmptyState>
  </div>

  <AgentRevokeDialog
    :open="!!revokeTarget"
    :hostname="revokeTarget?.hostname ?? ''"
    :steps="revokeSteps"
    @confirm="confirmRevoke"
    @cancel="revokeTarget = null"
  />
</template>

<style scoped src="./settingsSection.css"></style>

<style scoped>
.faint {
  color: var(--fg-faint);
}

.muted {
  color: var(--fg-muted);
}

td .mono.muted {
  font-size: inherit;
}

.agents-callout,
.agents-tbl-wrap {
  margin-top: var(--space-3);
}

/* Full section width, as the policy note above the Terminal table: it heads a table, not a control. */
.agents-help {
  max-width: none;
  margin: var(--space-2) 0 0;
}

.agents-callout > svg {
  flex: none;
  margin-top: var(--space-0-5);
}

/* The status cell's two pills stay on one line; each carries its word, never colour alone. A date
   stays whole in Chinese, which would otherwise break it after any character. */
.not-bound,
.build,
.status-cell,
.when:lang(zh) {
  white-space: nowrap;
}

.agent-revoked {
  margin-left: var(--space-1-5);
}

/* Wraps inside the nowrap pinned cell: only the Revoke button sets the column's width. */
.revoked-at {
  white-space: normal;
  font-size: var(--text-caption);
}

/* The build marker and the error row's label share the condensed caps label type. */
.agent-skew,
.agent-err-full .k {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
}

/* A different build is an upgrade Runhold has not been told to make, not a fault, so the marker is
   neutral rather than the warn family. */
.agent-skew {
  margin-left: var(--space-2);
  font-weight: var(--weight-semibold);
  background: var(--surface-3);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-xs);
  padding: var(--space-0-5) var(--space-1-5);
}

.tbl > tbody > tr.agent-err-row > td {
  background: var(--surface-1);
  padding-top: var(--space-2-5);
  padding-bottom: var(--space-3);
}

.agent-err-full {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--space-2);
}

.agent-err-pre {
  margin: 0;
  width: 100%;
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  line-height: var(--lh-relaxed);
  color: var(--fg);
  background: var(--surface-3);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  padding: var(--space-2-5) var(--space-3);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
</style>
