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
  networks: Array<{ name: string; ip?: string | null }>
  empty?: string
}>()

const { t } = useI18n()
</script>

<template>
  <template v-if="networks.length">
    <table class="spectbl">
      <thead>
        <tr>
          <th>{{ t('detail.networks.name') }}</th>
          <th>{{ t('detail.networks.ip') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="(n, i) in networks"
          :key="i"
        >
          <td>{{ n.name }}</td>
          <td class="mono">
            {{ n.ip ?? '—' }}
          </td>
        </tr>
      </tbody>
    </table>
  </template>
  <p
    v-else
    class="spec-empty"
  >
    {{ empty ?? t('detail.empty.noNetworks') }}
  </p>
</template>

<style scoped>
.mono { font-family: var(--font-mono); font-size: var(--text-caption); }
</style>
