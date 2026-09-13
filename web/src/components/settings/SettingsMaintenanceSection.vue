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
import { GitBranch } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import EmptyState from '@/components/EmptyState.vue'

const { t } = useI18n()
</script>

<template>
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

<style scoped src="./settingsSection.css"></style>
