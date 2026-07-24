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
  ports: Array<{ published?: number | null; target?: number | null; proto?: string | null }>
  empty?: string
}>()

const { t } = useI18n()
</script>

<template>
  <template v-if="ports.length">
    <table class="spectbl">
      <thead>
        <tr>
          <th>{{ t('detail.ports.published') }}</th>
          <th>{{ t('detail.ports.target') }}</th>
          <th>{{ t('detail.ports.proto') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="(p, i) in ports"
          :key="i"
        >
          <td class="mono">
            {{ p.published ?? '—' }}
          </td>
          <td class="mono">
            {{ p.target ?? '—' }}
          </td>
          <td class="mono">
            {{ p.proto ?? '—' }}
          </td>
        </tr>
      </tbody>
    </table>
  </template>
  <p
    v-else
    class="spec-empty"
  >
    {{ empty ?? t('detail.empty.noPorts') }}
  </p>
</template>

<style scoped>
.mono { font-family: var(--font-mono); font-size: var(--text-caption); }
</style>
