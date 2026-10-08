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
import { Info, Package } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import EmptyState from '@/components/EmptyState.vue'
import TableScrollWrap from '@/components/TableScrollWrap.vue'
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
            {{ t('settings.page.sections.registries') }}
          </div>
          <div class="d">
            {{ t('settings.registries.desc') }}
          </div>
        </div>
      </div>
      <template v-if="serverInfo?.registryHosts?.length">
        <TableScrollWrap>
          <table class="tbl">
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
        </TableScrollWrap>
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
      <div class="scope registries-note">
        <Info
          :size="14"
          aria-hidden="true"
        />
        <span>{{ t('settings.registries.note') }}</span>
      </div>
    </template>
  </div>
</template>

<style scoped src="./settingsSection.css"></style>

<style scoped>
.registries-note {
  margin-top: var(--space-3-5);
}

.registries-note > svg {
  flex: none;
  margin-top: var(--space-0-5);
}
</style>
