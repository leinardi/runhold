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

<style scoped src="./settingsSection.css"></style>

<style scoped>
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
</style>
