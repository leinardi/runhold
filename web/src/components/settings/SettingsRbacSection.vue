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
import { Users } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import EmptyState from '@/components/EmptyState.vue'
import type { ServerInfo } from '@/api/server'

defineProps<{ serverInfo: ServerInfo | undefined; serverInfoError: boolean }>()

const { t } = useI18n()
</script>

<template>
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

<style scoped src="./settingsSection.css"></style>

<style scoped>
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
</style>
