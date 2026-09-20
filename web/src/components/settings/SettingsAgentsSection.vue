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
import { ChevronDown, ChevronUp, CircleAlert, Info, Radio, ShieldOff } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { useQueryClient } from '@tanstack/vue-query'
import AgentPill from '@/components/AgentPill.vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import CopyableId from '@/components/detail/CopyableId.vue'
import EmptyState from '@/components/EmptyState.vue'
import RelTime from '@/components/RelTime.vue'
import { useSession } from '@/composables/useSession'
import { useToast } from '@/composables/useToast'
import { agentKeys, type Agent } from '@/api/agents'
import { revokeAgent } from '@/api/mutations'
import { errorMessage } from '@/api/errors'

const props = defineProps<{
  agentsData: Agent[] | undefined
  // The agent build the controller expects (its own), or null before the controller has said.
  targetVersion?: string | null
}>()

const { t } = useI18n()
const queryClient = useQueryClient()
const toast = useToast()
const { isAdmin } = useSession()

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

// The agent an admin has asked to revoke, held until the confirmation is answered.
const revokeTarget = ref<Agent | null>(null)

// The agent whose revocation is in flight, not a section-wide flag: one confirm must not disable
// every other row's action.
const revokingAgentId = ref<string | null>(null)

// The blast radius, stated as consequences rather than as a warning: what stops, what does not, and
// what it takes to undo it. Nothing here touches a deployment — the containers and services on that
// host keep running exactly as declared.
const revokeWhatWillHappen = computed(() => [
  { kind: 'destructive' as const, text: t('settings.agents.revokeNoteSession') },
  { kind: 'warning' as const, text: t('settings.agents.revokeNoteStale') },
  { kind: 'info' as const, text: t('settings.agents.revokeNoteIac') },
  { kind: 'info' as const, text: t('settings.agents.revokeNoteReenroll') },
  { kind: 'info' as const, text: t('settings.agents.revokeNoteAudit') },
])

async function confirmRevoke() {
  const target = revokeTarget.value
  if (!target) return

  // Closed before the request: the confirmation has been given, and the outcome is a toast rather
  // than a dialog left hanging over the table.
  revokeTarget.value = null
  revokingAgentId.value = target.agentId

  try {
    await revokeAgent(target.agentId)
    toast.success(t('toast.agentRevoked', { hostname: target.hostname }), {
      actionLabel: t('common.action.viewInActivity'),
      actionTo: '/activity',
    })
  }
  catch (err) {
    toast.error(errorMessage(err, t('toast.agentRevokeFailed')))
  }
  finally {
    revokingAgentId.value = null
    // Refetched either way: a 409 means someone else revoked it first, and the list is what says
    // so rather than this client's guess.
    void queryClient.invalidateQueries({ queryKey: agentKeys.all })
  }
}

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
              ? t('settings.agents.summaryWithTarget', { n: agents.length, version: targetVersion })
              : t('settings.agents.summary', { n: agents.length }) }}
          </template>
        </div>
      </div>
    </div>
    <template v-if="agentsData?.length">
      <div
        v-if="unboundCount > 0 || differingCount > 0 || revokedCount > 0"
        class="scope agents-callout"
      >
        <Info
          :size="14"
          aria-hidden="true"
        />
        <span>
          <template v-if="unboundCount > 0">
            <b>{{ t('settings.agents.unboundCount', unboundCount) }}</b>
            {{ t('settings.agents.unboundWhy') }}
          </template>
          <template v-if="differingCount > 0">
            <b>{{ t('settings.agents.differingCount', differingCount) }}</b>
            {{ t('settings.agents.differingWhy') }}
          </template>
          <template v-if="revokedCount > 0">
            <b>{{ t('settings.agents.revokedCount', revokedCount) }}</b>
            {{ t('settings.agents.revokedWhy') }}
          </template>
        </span>
      </div>
      <div class="tbl-scroll">
        <table class="set-tbl">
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
                <td class="mono">
                  {{ agent.hostname }}
                </td>
                <td>
                  <!-- Absent, not blank: an unbound agent is a state to name, not a gap. -->
                  <span
                    v-if="agent.nodeId"
                    class="mono muted"
                    :title="agent.nodeId"
                  >{{ agent.nodeId.slice(0, 12) }}</span>
                  <span
                    v-else
                    class="pill warn not-bound"
                  >
                    <span class="d" />
                    {{ t('settings.agents.notBound') }}
                  </span>
                </td>
                <td class="status-cell">
                  <AgentPill :status="agent.status" />
                  <!-- Beside the connection status, never instead of it: the pill still answers
                       "is this host talking to the controller", and this answers "may it". -->
                  <span
                    v-if="isRevoked(agent)"
                    class="pill danger agent-revoked"
                    :title="t('settings.agents.revokedTitle')"
                  >
                    <ShieldOff
                      :size="12"
                      aria-hidden="true"
                    />
                    {{ t('settings.agents.revoked') }}
                  </span>
                </td>
                <td class="build">
                  <span
                    class="mono muted"
                    :class="{ faint: !agent.version }"
                  >{{ agent.version ?? '—' }}</span>
                  <span
                    v-if="buildDiffers(agent)"
                    class="agent-skew"
                    :title="t('settings.agents.versionDiffersTitle', { version: targetVersion })"
                  >{{ t('settings.agents.versionDiffers') }}</span>
                </td>
                <td class="faint">
                  {{ new Date(agent.enrolledAt).toLocaleDateString() }}
                </td>
                <td class="faint">
                  {{ agent.lastSeenAt ? new Date(agent.lastSeenAt).toLocaleString() : '—' }}
                </td>
                <td class="agent-err-cell">
                  <button
                    v-if="agent.lastError"
                    type="button"
                    class="agent-err"
                    :aria-expanded="openErrorFor === agent.agentId"
                    :aria-label="openErrorFor === agent.agentId
                      ? t('settings.agents.hideError', { hostname: agent.hostname })
                      : t('settings.agents.showError', { hostname: agent.hostname })"
                    @click="toggleError(agent.agentId)"
                  >
                    <CircleAlert
                      :size="13"
                      aria-hidden="true"
                    />
                    <span class="agent-err-t">{{ agent.lastError }}</span>
                    <component
                      :is="openErrorFor === agent.agentId ? ChevronUp : ChevronDown"
                      :size="13"
                      aria-hidden="true"
                    />
                  </button>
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
                >
                  <div
                    class="qa"
                    role="toolbar"
                    :aria-label="t('settings.agents.tableActions')"
                  >
                    <button
                      v-if="!isRevoked(agent)"
                      type="button"
                      class="iconact iconact--danger"
                      :disabled="revokingAgentId === agent.agentId"
                      :aria-label="t('settings.agents.revokeAction', { hostname: agent.hostname })"
                      :title="t('settings.agents.revokeAction', { hostname: agent.hostname })"
                      @click="revokeTarget = agent"
                    >
                      <ShieldOff :size="15" />
                    </button>
                    <!-- An already-revoked agent has nothing left to withdraw; when it was is the
                         useful answer in its place. -->
                    <span
                      v-else-if="agent.revokedAt"
                      class="faint revoked-at"
                    >
                      <RelTime :value="agent.revokedAt" />
                    </span>
                  </div>
                </td>
              </tr>
              <tr
                v-if="openErrorFor === agent.agentId && agent.lastError"
                class="agent-err-row"
              >
                <td :colspan="isAdmin ? 8 : 7">
                  <div class="agent-err-full">
                    <div class="k">
                      {{ t('settings.agents.errorReportedBy', { hostname: agent.hostname }) }}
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
      </div>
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

  <ConfirmDangerDialog
    v-if="revokeTarget"
    :open="!!revokeTarget"
    :title="t('settings.agents.revokeTitle')"
    :description="t('settings.agents.revokeDescription', { hostname: revokeTarget.hostname })"
    :confirm-label="t('settings.agents.revokeConfirm')"
    :danger="true"
    :scope="'node'"
    :scope-node="revokeTarget.hostname"
    :what-will-happen="revokeWhatWillHappen"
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

.agents-callout {
  margin-top: var(--space-3);
}

.agents-callout > svg {
  flex: none;
  margin-top: var(--space-0-5);
}

.tbl-scroll {
  margin-top: var(--space-3);
  overflow-x: auto;
}

.not-bound {
  white-space: nowrap;
}

.status-cell {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  flex-wrap: wrap;
}

/* Paired with an icon and a word, never colour alone: the row is already carrying an offline pill
   in the same cell, and the two must not be told apart by hue. */
.agent-revoked {
  white-space: nowrap;
}

.revoked-at {
  white-space: nowrap;
  font-size: var(--text-caption);
}

.build {
  white-space: nowrap;
}

/* A different build is an upgrade Runhold has not been told to make, not a fault, so the marker is
   neutral rather than the warn family. */
.agent-skew {
  margin-left: var(--space-2);
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  font-weight: var(--weight-semibold);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
  background: var(--surface-3);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-xs);
  padding: var(--space-0-5) var(--space-1-5);
}

.agent-err {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  max-width: 100%;
  padding: 0;
  border: none;
  background: none;
  text-align: left;
  color: var(--warn-fg);
  font-family: var(--font-sans);
  font-size: var(--text-caption);
  cursor: pointer;
}

.agent-err > svg {
  flex: none;
}

/* A real cap: under table-layout auto a td max-width is advisory, so the column is sized from this
   element's intrinsic nowrap width unless it is bounded here. */
.agent-err .agent-err-t {
  flex: 0 1 auto;
  max-width: 28ch;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.agent-err:hover .agent-err-t,
.agent-err:focus-visible .agent-err-t {
  text-decoration: underline;
}

.set-tbl tr.agent-err-row td {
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

.agent-err-full .k {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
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
