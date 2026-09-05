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
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Shield,
  Users,
  Radio,
  Package,
  Bell,
  GitBranch,
  SquareTerminal,
  Archive,
  Palette,
  Monitor,
  Sun,
  Moon,
  ExternalLink,
  Square,
} from '@lucide/vue'
import { RouterLink, useRouter } from 'vue-router'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { useTheme } from '@/composables/useTheme'
import { useDensity } from '@/composables/useDensity'
import { useSession } from '@/composables/useSession'
import { useToast } from '@/composables/useToast'
import EmptyState from '@/components/EmptyState.vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import NodeChip from '@/components/NodeChip.vue'
import RelTime from '@/components/RelTime.vue'
import TableScrollWrap from '@/components/TableScrollWrap.vue'
import { serverKeys, getServerInfo } from '@/api/server'
import { agentKeys, listAgents } from '@/api/agents'
import { listTerminalSessions, terminalSessionKeys, type TerminalSession } from '@/api/terminal'
import { endTerminalSession } from '@/api/mutations'
import { errorMessage } from '@/api/errors'

const { t } = useI18n()
const router = useRouter()
const queryClient = useQueryClient()
const toast = useToast()
const { isAdmin } = useSession()

const { data: serverInfo, isError: serverInfoError } = useQuery({
  queryKey: serverKeys.info(),
  queryFn: ({ signal }) => getServerInfo(signal),
  staleTime: 60_000,
})

const { data: agentsData } = useQuery({
  queryKey: agentKeys.list(),
  queryFn: ({ signal }) => listAgents(signal),
})

type Section = 'authentication' | 'rbac' | 'agents' | 'registries' | 'notifications' | 'maintenance' | 'terminal' | 'audit' | 'appearance'

const SECTIONS: { id: Section; icon: typeof Shield }[] = [
  { id: 'authentication', icon: Shield },
  { id: 'rbac', icon: Users },
  { id: 'agents', icon: Radio },
  { id: 'registries', icon: Package },
  { id: 'notifications', icon: Bell },
  { id: 'maintenance', icon: GitBranch },
  { id: 'terminal', icon: SquareTerminal },
  { id: 'audit', icon: Archive },
  { id: 'appearance', icon: Palette },
]

const activeSection = ref<Section>('appearance')

const currentSection = computed(() => SECTIONS.find((s) => s.id === activeSection.value))
// eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
const currentSectionLabel = computed(() => currentSection.value ? t(`settings.page.sections.${currentSection.value.id}`) : activeSection.value)

// Only while the section is open, and never for a viewer: both terminal endpoints are admin-only,
// so a viewer's request would 403 and read as a broken section rather than as a role. The event
// stream invalidates this key whenever a session changes anywhere (useEventStream).
const {
  data: terminalSessions,
  isError: terminalSessionsError,
} = useQuery({
  queryKey: terminalSessionKeys.list(),
  queryFn: ({ signal }) => listTerminalSessions(signal),
  enabled: computed(() => activeSection.value === 'terminal' && isAdmin.value),
})

const endTarget = ref<TerminalSession | null>(null)

// The session whose end is in flight, not a page-wide flag: one confirm must not disable the End
// button of every other row.
const endingSessionId = ref<string | null>(null)

// The consequences of ending a session do not depend on where it was ended from, so the copy the
// drawer introduced (D9) is the copy here; only the title and description name this row's target.
const endWhatWillHappen = computed(() => [
  { kind: 'destructive' as const, text: t('drawer.terminal.endNote') },
  { kind: 'info' as const, text: t('drawer.terminal.endNoteAudit') },
])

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

const { theme, setTheme } = useTheme()
const { density, setDensity } = useDensity()

const mq = window.matchMedia('(prefers-reduced-motion: reduce)')
const reducedMotion = ref(mq.matches)

function applyReducedMotion(value: boolean) {
  if (value) {
    document.documentElement.setAttribute('data-reduce-motion', 'true')
  } else {
    document.documentElement.removeAttribute('data-reduce-motion')
  }
}

function onMqChange(e: MediaQueryListEvent) {
  reducedMotion.value = e.matches
  applyReducedMotion(e.matches)
}

onMounted(() => {
  applyReducedMotion(reducedMotion.value)
  mq.addEventListener('change', onMqChange)
})

onBeforeUnmount(() => {
  mq.removeEventListener('change', onMqChange)
})

function toggleReducedMotion() {
  reducedMotion.value = !reducedMotion.value
  applyReducedMotion(reducedMotion.value)
}
</script>

<template>
  <div class="settings">
    <div class="page-head">
      <div>
        <h1>{{ t('settings.page.heading') }}</h1>
        <p class="sub">
          {{ t('settings.page.sub') }}
        </p>
      </div>
    </div>

    <div class="settings-grid">
      <!-- Left nav -->
      <nav
        class="settings-nav"
        :aria-label="t('settings.page.navAriaLabel')"
      >
        <button
          v-for="s in SECTIONS"
          :key="s.id"
          class="set-item"
          :class="{ active: activeSection === s.id }"
          :aria-current="activeSection === s.id ? 'true' : undefined"
          @click="activeSection = s.id"
        >
          <component
            :is="s.icon"
            :size="16"
            :stroke-width="1.75"
          />
          <!-- eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys -->
          {{ t(`settings.page.sections.${s.id}`) }}
        </button>
      </nav>

      <!-- Panel -->
      <div class="card settings-panel">
        <!-- Appearance section -->
        <template v-if="activeSection === 'appearance'">
          <div class="card-b">
            <div class="set-sechead">
              <div>
                <div class="h">
                  {{ t('settings.page.sections.appearance') }}
                </div>
                <div class="d">
                  {{ t('settings.appearance.desc') }}
                </div>
              </div>
            </div>
            <!-- Theme -->
            <div class="set-row">
              <div>
                <div class="set-label">
                  {{ t('settings.appearance.theme.label') }}
                </div>
                <div class="set-help">
                  {{ t('settings.appearance.theme.help') }}
                </div>
              </div>
              <div
                class="seg"
                role="radiogroup"
                :aria-label="t('settings.appearance.theme.label')"
              >
                <button
                  role="radio"
                  :aria-checked="theme === 'system'"
                  class="seg-btn"
                  :class="{ on: theme === 'system' }"
                  @click="setTheme('system')"
                >
                  <Monitor :size="14" />{{ t('settings.appearance.theme.system') }}
                </button>
                <button
                  role="radio"
                  :aria-checked="theme === 'light'"
                  class="seg-btn"
                  :class="{ on: theme === 'light' }"
                  @click="setTheme('light')"
                >
                  <Sun :size="14" />{{ t('settings.appearance.theme.light') }}
                </button>
                <button
                  role="radio"
                  :aria-checked="theme === 'dark'"
                  class="seg-btn"
                  :class="{ on: theme === 'dark' }"
                  @click="setTheme('dark')"
                >
                  <Moon :size="14" />{{ t('settings.appearance.theme.dark') }}
                </button>
              </div>
            </div>

            <!-- Reduce motion -->
            <div class="set-row">
              <div>
                <div class="set-label">
                  {{ t('settings.appearance.reduceMotion.label') }}
                </div>
                <div class="set-help">
                  {{ t('settings.appearance.reduceMotion.help') }}
                </div>
              </div>
              <button
                role="switch"
                :aria-checked="reducedMotion"
                class="switch"
                :class="{ on: reducedMotion }"
                @click="toggleReducedMotion"
              >
                <span class="knob" />
              </button>
            </div>

            <!-- Density -->
            <div class="set-row">
              <div>
                <div class="set-label">
                  {{ t('settings.appearance.density.label') }}
                </div>
                <div class="set-help">
                  {{ t('settings.appearance.density.help') }}
                </div>
              </div>
              <div
                class="seg"
                role="radiogroup"
                :aria-label="t('settings.appearance.density.label')"
              >
                <button
                  role="radio"
                  :aria-checked="density === 'comfortable'"
                  class="seg-btn"
                  :class="{ on: density === 'comfortable' }"
                  @click="setDensity('comfortable')"
                >
                  {{ t('settings.appearance.density.comfortable') }}
                </button>
                <button
                  role="radio"
                  :aria-checked="density === 'compact'"
                  class="seg-btn"
                  :class="{ on: density === 'compact' }"
                  @click="setDensity('compact')"
                >
                  {{ t('settings.appearance.density.compact') }}
                </button>
              </div>
            </div>
          </div>
        </template>

        <!-- Authentication section -->
        <template v-else-if="activeSection === 'authentication'">
          <div class="card-b">
            <div
              v-if="serverInfoError"
              class="set-error"
            >
              {{ t('settings.page.loadError') }}
            </div>
            <template v-else>
              <div class="set-sechead">
                <div>
                  <div class="h">
                    {{ t('settings.page.sections.authentication') }}
                  </div>
                  <div class="d">
                    {{ t('settings.authentication.desc') }}
                  </div>
                </div>
              </div>
              <div class="set-row">
                <div>
                  <div class="set-label">
                    {{ t('settings.authentication.modeLabel') }}
                  </div>
                  <div class="set-help">
                    {{ t('settings.authentication.modeHelp') }}
                  </div>
                </div>
                <span class="set-value">
                  <!-- eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys -->
                  {{ serverInfo ? t(`settings.authentication.modes.${serverInfo.authMode}`) : '—' }}
                </span>
              </div>
              <div
                v-if="serverInfo?.authMode === 'reverse_proxy'"
                class="set-row"
              >
                <div>
                  <div class="set-label">
                    {{ t('settings.authentication.headerUser') }}
                  </div>
                  <div class="set-help">
                    {{ t('settings.authentication.headerUserHelp') }}
                  </div>
                </div>
                <span class="set-value mono">{{ t('settings.authentication.headerUserValue') }}</span>
              </div>
            </template>
          </div>
        </template>

        <!-- RBAC section -->
        <template v-else-if="activeSection === 'rbac'">
          <div class="card-b">
            <div
              v-if="serverInfoError"
              class="set-error"
            >
              {{ t('settings.page.loadError') }}
            </div>
            <template v-else>
              <div class="set-sechead">
                <div>
                  <div class="h">
                    {{ t('settings.page.sections.rbac') }}
                  </div>
                  <div class="d">
                    {{ t('settings.rbac.desc') }}
                  </div>
                </div>
              </div>
              <!-- api_tokens: show token name + role -->
              <template v-if="serverInfo?.authMode === 'api_tokens' && serverInfo.apiTokens?.length">
                <table class="set-tbl">
                  <thead>
                    <tr>
                      <th>{{ t('settings.rbac.tableActor') }}</th>
                      <th>{{ t('settings.rbac.tableRole') }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr
                      v-for="tok in serverInfo.apiTokens"
                      :key="tok.name"
                    >
                      <td>{{ tok.name }}</td>
                      <td>
                        <span :class="['role-badge', tok.role]">{{ tok.role === 'admin' ? t('settings.rbac.roleAdmin') : t('settings.rbac.roleViewer') }}</span>
                      </td>
                    </tr>
                  </tbody>
                </table>
              </template>
              <!-- reverse_proxy: show role map -->
              <template v-else-if="serverInfo?.authMode === 'reverse_proxy' && serverInfo.roleMap && Object.keys(serverInfo.roleMap).length">
                <table class="set-tbl">
                  <thead>
                    <tr>
                      <th>{{ t('settings.rbac.tableActor') }}</th>
                      <th>{{ t('settings.rbac.tableRole') }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr
                      v-for="(role, actor) in serverInfo.roleMap"
                      :key="actor"
                    >
                      <td>{{ actor }}</td>
                      <td>
                        <span :class="['role-badge', role]">{{ role === 'admin' ? t('settings.rbac.roleAdmin') : t('settings.rbac.roleViewer') }}</span>
                      </td>
                    </tr>
                  </tbody>
                </table>
              </template>
              <EmptyState
                v-else
                variant="plain"
                :heading="t('settings.rbac.empty')"
              >
                <template #icon>
                  <Users :size="20" />
                </template>
              </EmptyState>
            </template>
          </div>
        </template>

        <!-- Agents section -->
        <template v-else-if="activeSection === 'agents'">
          <div class="card-b">
            <div class="set-sechead">
              <div>
                <div class="h">
                  {{ t('settings.page.sections.agents') }}
                </div>
                <div class="d">
                  {{ t('settings.agents.desc') }}
                </div>
              </div>
            </div>
            <template v-if="agentsData?.length">
              <table class="set-tbl">
                <thead>
                  <tr>
                    <th>{{ t('settings.agents.tableHostname') }}</th>
                    <th>{{ t('settings.agents.tableStatus') }}</th>
                    <th>{{ t('settings.agents.tableEnrolled') }}</th>
                    <th>{{ t('settings.agents.tableSeen') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr
                    v-for="agent in agentsData"
                    :key="agent.agentId"
                  >
                    <td>{{ agent.hostname }}</td>
                    <td>
                      <span :class="['status-dot', agent.status]" />
                      {{ agent.status }}
                    </td>
                    <td class="faint">
                      {{ new Date(agent.enrolledAt).toLocaleDateString() }}
                    </td>
                    <td class="faint">
                      {{ agent.lastSeenAt ? new Date(agent.lastSeenAt).toLocaleString() : '—' }}
                    </td>
                  </tr>
                </tbody>
              </table>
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
        </template>

        <!-- Registries section -->
        <template v-else-if="activeSection === 'registries'">
          <div class="card-b">
            <div
              v-if="serverInfoError"
              class="set-error"
            >
              {{ t('settings.page.loadError') }}
            </div>
            <template v-else>
              <div class="set-sechead">
                <div>
                  <div class="h">
                    {{ t('settings.page.sections.registries') }}
                  </div>
                  <div class="d">
                    {{ t('settings.registries.desc') }}
                  </div>
                </div>
              </div>
              <template v-if="serverInfo?.registryHosts?.length">
                <table class="set-tbl">
                  <thead>
                    <tr>
                      <th>{{ t('settings.registries.tableHost') }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr
                      v-for="host in serverInfo.registryHosts"
                      :key="host"
                    >
                      <td class="mono">
                        {{ host }}
                      </td>
                    </tr>
                  </tbody>
                </table>
              </template>
              <EmptyState
                v-else-if="serverInfo"
                variant="plain"
                :heading="t('settings.registries.empty')"
              >
                <template #icon>
                  <Package :size="20" />
                </template>
              </EmptyState>
            </template>
          </div>
        </template>

        <!-- Audit section -->
        <template v-else-if="activeSection === 'audit'">
          <div class="card-b">
            <div class="set-sechead">
              <div>
                <div class="h">
                  {{ t('settings.page.sections.audit') }}
                </div>
                <div class="d">
                  {{ t('settings.audit.desc') }}
                </div>
              </div>
            </div>
            <div class="set-row">
              <div>
                <div class="set-label">
                  {{ t('settings.audit.heading') }}
                </div>
                <div class="set-help">
                  {{ t('settings.audit.body') }}
                </div>
              </div>
              <button
                class="set-link-btn"
                @click="router.push('/activity')"
              >
                <ExternalLink :size="14" />
                {{ t('settings.audit.activityLink') }}
              </button>
            </div>
          </div>
        </template>

        <!-- Notifications (file-defined config, no UI editor — see notify docs) -->
        <template v-else-if="activeSection === 'notifications'">
          <div class="card-b">
            <div class="set-sechead">
              <div>
                <div class="h">
                  {{ t('settings.page.sections.notifications') }}
                </div>
                <div class="d">
                  {{ t('settings.notifications.desc') }}
                </div>
              </div>
            </div>
            <EmptyState
              variant="plain"
              :heading="t('settings.notifications.emptyHeading')"
              :body="t('settings.notifications.futureNote')"
            >
              <template #icon>
                <Bell :size="20" />
              </template>
            </EmptyState>
          </div>
        </template>

        <!-- Maintenance config source (file-defined config, no UI job editor) -->
        <template v-else-if="activeSection === 'maintenance'">
          <div class="card-b">
            <div class="set-sechead">
              <div>
                <div class="h">
                  {{ t('settings.page.sections.maintenance') }}
                </div>
                <div class="d">
                  {{ t('settings.maintenance.desc') }}
                </div>
              </div>
            </div>
            <EmptyState
              variant="plain"
              :heading="t('settings.maintenance.emptyHeading')"
              :body="t('settings.maintenance.futureNote')"
            >
              <template #icon>
                <GitBranch :size="20" />
              </template>
            </EmptyState>
          </div>
        </template>

        <!-- Terminal policy: policy itself is file-defined, so what this section offers is the
             live sessions that policy produced, and the one intervention over them. -->
        <template v-else-if="activeSection === 'terminal'">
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
            <TableScrollWrap v-else-if="terminalSessions?.items.length">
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
                    v-for="session in terminalSessions.items"
                    :key="session.sessionId"
                  >
                    <th
                      scope="row"
                      class="rowhead"
                    >
                      <RouterLink :to="`/containers/${session.containerId}`">
                        {{ session.containerName || session.containerId.slice(0, 12) }}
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
                      <RelTime :value="session.lastInputAt" />
                    </td>
                    <td
                      :data-label="t('settings.terminal.tableActions')"
                      class="col-actions"
                    >
                      <!-- No role check on the button: the whole table sits behind the admin
                           branch above, so a viewer never reaches this affordance. -->
                      <div
                        class="qa"
                        role="toolbar"
                        :aria-label="t('settings.terminal.tableActions')"
                      >
                        <button
                          class="iconact iconact--danger"
                          :disabled="endingSessionId === session.sessionId"
                          :aria-label="t('settings.terminal.endAction')"
                          :title="t('settings.terminal.endAction')"
                          @click="endTarget = session"
                        >
                          <Square :size="15" />
                        </button>
                      </div>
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
          </div>
        </template>

        <!-- Fallback (should never render given exhaustive section list above) -->
        <template v-else>
          <div class="card-b">
            <EmptyState
              variant="plain"
              :heading="currentSectionLabel"
              :body="t('settings.page.placeholderBody')"
            >
              <template #icon>
                <component
                  :is="currentSection?.icon"
                  :size="20"
                  :stroke-width="1.75"
                />
              </template>
            </EmptyState>
          </div>
        </template>
      </div>
    </div>
  </div>

  <ConfirmDangerDialog
    v-if="endTarget"
    :open="!!endTarget"
    :title="t('settings.terminal.endTitle')"
    :description="t('settings.terminal.endDescription', { container: endTarget.containerName || endTarget.containerId.slice(0, 12) })"
    :confirm-label="t('settings.terminal.endAction')"
    :danger="true"
    :what-will-happen="endWhatWillHappen"
    @confirm="confirmEndTerminalSession"
    @cancel="endTarget = null"
  />
</template>

<style scoped>
.settings {
  display: flex;
  flex-direction: column;
}

.page-head {
  margin-bottom: var(--space-5);
  line-height: normal;
}

.page-head h1 {
  font-size: var(--text-3xl);
  font-weight: var(--weight-semibold);
  color: var(--fg);
  margin: 0;
  letter-spacing: -0.01em;
}

.sub {
  font-size: var(--text-sm);
  color: var(--fg-subtle);
  margin: 0;
}

.settings-grid {
  display: grid;
  grid-template-columns: 232px 1fr;
  gap: var(--space-4-5);
  align-items: start;
}

@media (max-width: 768px) {
  .settings-grid {
    grid-template-columns: 1fr;
  }
}

.settings-nav {
  display: flex;
  flex-direction: column;
  gap: var(--space-0-5);
}

.set-item {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  height: 34px;
  padding: 0 var(--space-3);
  border-radius: var(--radius-md);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
  color: var(--fg-muted);
  background: none;
  border: 1px solid transparent;
  text-align: left;
  cursor: pointer;
  width: 100%;
}

.set-item:hover {
  background: var(--surface-2);
  color: var(--fg);
}

.set-item.active {
  background: var(--surface-2);
  color: var(--fg);
  border-color: var(--border-subtle);
}

.card {
  background: var(--surface-2);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  overflow: hidden;
}

/* Panel height is content-driven — it grows and shrinks with the active
   section. Empty states supply their own vertical rhythm via .card-b padding. */
.settings-panel {
  align-self: start;
}

.card-b {
  padding: var(--space-4);
}

/* Section header — every section opens with a title + description, so
   sections read consistently no matter how much content follows. */
.set-sechead {
  display: flex;
  align-items: flex-start;
  gap: var(--space-4);
  padding-bottom: var(--space-3-5);
  margin-bottom: var(--space-1);
  border-bottom: 1px solid var(--border-subtle);
}

.set-sechead .h {
  font-size: var(--text-md);
  font-weight: var(--weight-semibold);
}

.set-sechead .d {
  font-size: var(--text-caption);
  color: var(--fg-subtle);
  margin-top: var(--space-1);
  line-height: 1.5;
  max-width: 60ch;
}

.set-sechead .right {
  margin-left: auto;
  flex: none;
}

.set-row {
  display: flex;
  align-items: center;
  gap: var(--space-5);
  padding: var(--space-4) 0;
  border-bottom: 1px solid var(--border-subtle);
}

.set-row:first-child {
  padding-top: var(--space-3-5);
}

.set-row:last-child {
  border-bottom: none;
  padding-bottom: var(--space-1);
}

.set-row > div:first-child {
  flex: 1;
}

.set-label {
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
}

.set-help {
  font-size: var(--text-caption);
  color: var(--fg-muted);
  margin-top: var(--space-1);
  line-height: 1.5;
  max-width: 420px;
}

.seg {
  display: inline-flex;
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  overflow: hidden;
  background: var(--surface-1);
  flex: none;
}

.seg-btn {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: 32px;
  padding: 0 var(--space-3);
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
  background: none;
  border: none;
  color: var(--fg-muted);
  border-right: 1px solid var(--border-subtle);
  cursor: pointer;
  white-space: nowrap;
}

.seg-btn:last-child {
  border-right: none;
}

.seg-btn.on {
  background: var(--primary-bg);
  color: var(--primary);
}

.switch {
  width: 42px;
  height: 24px;
  border-radius: var(--radius-full);
  background: var(--surface-4, var(--surface-3));
  border: 1px solid var(--border-default);
  position: relative;
  cursor: pointer;
  transition: background var(--dur-fast);
  flex: none;
}

.switch .knob {
  position: absolute;
  top: 2px;
  left: 2px;
  width: 18px;
  height: 18px;
  border-radius: 50%;
  background: var(--fg-subtle);
  transition:
    transform var(--dur-fast),
    background var(--dur-fast);
}

.switch.on {
  background: var(--primary);
  border-color: var(--primary);
}

.switch.on .knob {
  transform: translateX(18px);
  background: var(--fg-on-solid);
}

.set-value {
  font-size: var(--text-sm);
  color: var(--fg);
  font-weight: var(--weight-medium);
  white-space: nowrap;
}

.set-value.mono {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
}

.mono {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
}

.set-error {
  color: var(--danger);
  font-size: var(--text-sm);
  padding: var(--space-4);
}

/* The note that says where terminal policy actually lives. Full section width rather than the
   420px .set-help column, since it sits above a table rather than beside a control. */
.term-policy-note {
  max-width: none;
  margin: 0 0 var(--space-3);
}

/* The one action in Settings that stops something reads as destructive on hover, like the removal
   buttons on Resources. */
.iconact--danger:hover:not(:disabled) {
  color: var(--danger);
  border-color: var(--danger-border, var(--danger));
}

.set-tbl {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--text-sm);
}

.set-tbl th {
  text-align: left;
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
  color: var(--fg-muted);
  padding: var(--space-1-5) var(--space-2);
  border-bottom: 1px solid var(--border-subtle);
}

.set-tbl td {
  padding: var(--space-2) var(--space-2);
  border-bottom: 1px solid var(--border-subtle);
  color: var(--fg);
}

.set-tbl tr:last-child td {
  border-bottom: none;
}

.faint {
  color: var(--fg-faint);
}

.role-badge {
  display: inline-flex;
  align-items: center;
  padding: 0 var(--space-2);
  height: 20px;
  border-radius: var(--radius-sm);
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
  background: var(--surface-3);
  color: var(--fg-muted);
}

.role-badge.admin {
  background: var(--primary-bg);
  color: var(--primary);
}

.status-dot {
  display: inline-block;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--fg-faint);
  margin-right: var(--space-1-5);
  vertical-align: middle;
}

.status-dot.online {
  background: var(--success);
}

.status-dot.offline {
  background: var(--danger);
}

.set-link-btn {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  padding: 0 var(--space-3);
  height: 32px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-default);
  background: var(--surface-1);
  color: var(--fg);
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
  cursor: pointer;
  white-space: nowrap;
  flex: none;
}

.set-link-btn:hover {
  background: var(--surface-2);
  border-color: var(--border-subtle);
}
</style>
