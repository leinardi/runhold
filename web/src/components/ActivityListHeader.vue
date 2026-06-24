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

const { t } = useI18n()

defineProps<{
  compact?: boolean
}>()
</script>

<template>
  <div
    class="act-head"
    :class="{ 'act-head--compact': compact }"
    aria-hidden="true"
  >
    <span>{{ t('activity.list.headers.when') }}<span class="tz-badge">{{ t('common.utc') }}</span></span>
    <span />
    <span>{{ t('activity.list.headers.actor') }}</span>
    <span>{{ t('activity.list.headers.action') }}</span>
    <span>{{ t('activity.list.headers.target') }}</span>
    <span>{{ t('activity.list.headers.detail') }}</span>
    <span v-if="!compact" />
  </div>
</template>

<style scoped>
.act-head {
  display: grid;
  grid-template-columns: 150px 26px 84px 168px 180px 1fr auto;
  align-items: center;
  gap: var(--space-2-5);
  padding: var(--space-2) var(--space-4);
  border-bottom: 1px solid var(--border-default);
  background: var(--surface-2);
  font-family: var(--font-cond);
  font-size: var(--text-micro);
  font-weight: var(--weight-semibold);
  letter-spacing: var(--tracking-caps-tight);
  text-transform: uppercase;
  color: var(--fg-faint);
  position: sticky;
  top: 0;
  z-index: 1;
}

.act-head--compact {
  grid-template-columns: 150px 26px 84px 168px 180px 1fr;
}

@media (max-width: 768px) {
  .act-head {
    display: none;
  }
}
</style>
