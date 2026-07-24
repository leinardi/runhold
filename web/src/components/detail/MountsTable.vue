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

defineProps<{
  mounts: Array<{ type?: string | null; src?: string | null; dest?: string | null; ro?: boolean }>
  empty?: string
}>()

const { t } = useI18n()
</script>

<template>
  <template v-if="mounts.length">
    <table class="spectbl">
      <thead>
        <tr>
          <th>{{ t('detail.mounts.type') }}</th>
          <th>{{ t('detail.mounts.source') }}</th>
          <th>{{ t('detail.mounts.dest') }}</th>
          <th>{{ t('detail.mounts.mode') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="(m, i) in mounts"
          :key="i"
        >
          <td>{{ m.type ?? '—' }}</td>
          <td class="mono wrap">
            {{ m.src ?? '—' }}
          </td>
          <td class="mono wrap">
            {{ m.dest ?? '—' }}
          </td>
          <td>
            <span
              class="rwflag"
              :class="m.ro ? 'ro' : 'rw'"
            >{{ m.ro ? t('detail.mounts.ro') : t('detail.mounts.rw') }}</span>
          </td>
        </tr>
      </tbody>
    </table>
  </template>
  <p
    v-else
    class="spec-empty"
  >
    {{ empty ?? t('detail.empty.noMounts') }}
  </p>
</template>

<style scoped>
.mono { font-family: var(--font-mono); font-size: var(--text-caption); }
.wrap { overflow-wrap: anywhere; white-space: normal; }
</style>
