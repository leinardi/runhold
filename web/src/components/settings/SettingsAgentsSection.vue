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
import { Radio } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import AgentPill from '@/components/AgentPill.vue'
import EmptyState from '@/components/EmptyState.vue'
import type { Agent } from '@/api/agents'

defineProps<{ agentsData: Agent[] | undefined }>()

const { t } = useI18n()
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
        </div>
      </div>
    </div>
    <template v-if="agentsData?.length">
      <table class="set-tbl">
        <thead>
          <tr>
            <th>{{ t('settings.agents.tableHostname') }}</th>
            <th>{{ t('settings.agents.tableStatus') }}</th>
            <th>{{ t('settings.agents.tableError') }}</th>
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
              <AgentPill :status="agent.status" />
            </td>
            <td
              class="last-error"
              :class="{ faint: !agent.lastError }"
              :title="agent.lastError ?? undefined"
            >
              <span class="last-error__text">{{ agent.lastError ?? '—' }}</span>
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

<style scoped src="./settingsSection.css"></style>

<style scoped>
.faint {
  color: var(--fg-faint);
}

.last-error {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
}

/* Ellipsised on an inner block: max-width on a table cell is not honoured in an auto-layout table,
   so a long Docker error would widen the column instead of truncating. */
.last-error__text {
  display: block;
  max-width: 40ch;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
