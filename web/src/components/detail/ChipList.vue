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
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

const props = withDefaults(defineProps<{
  items: string[] | Record<string, string>
  kind?: 'label' | 'env'
  redacted?: boolean
  empty?: string
}>(), {
  empty: undefined,
  kind: 'env',
})

const { t } = useI18n()

const MAX = 40

interface Row { k: string; v: string | null }

const allRows = computed<Row[]>(() => {
  if (Array.isArray(props.items)) {
    return props.items.map((item) => ({ k: item, v: null }))
  }
  return Object.entries(props.items).map(([k, v]) => ({ k, v }))
})

const rows = computed(() => allRows.value.slice(0, MAX))
const overflow = computed(() => Math.max(0, allRows.value.length - MAX))
</script>

<template>
  <div
    v-if="rows.length"
    class="chiplist"
  >
    <span
      v-for="row in rows"
      :key="row.k"
      class="speckip"
      :class="kind"
    >
      <!-- Key and value set apart by colour and the chip's gap, as the design system writes a
           label: a ":" would read as part of either. -->
      <span class="ck">{{ row.k }}</span>
      <span
        v-if="!redacted && row.v"
        class="cv"
      >{{ row.v }}</span>
    </span>
    <span
      v-if="overflow > 0"
      class="speckip faint"
    >{{ t('detail.overflow', { n: overflow }, overflow) }}</span>
  </div>
  <p
    v-else
    class="spec-empty"
  >
    {{ empty ?? t('detail.empty.noItems') }}
  </p>
</template>
