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
import { ExternalLink } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'

const { t } = useI18n()
const router = useRouter()
</script>

<template>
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

<style scoped src="./settingsSection.css"></style>

<style scoped>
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
