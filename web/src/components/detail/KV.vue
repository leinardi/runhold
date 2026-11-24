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
interface KVRow {
  k: string
  v?: string | null
  mono?: boolean
  muted?: boolean
  /** A value that is a control (a copyable ID, a link, a pill): the caller fills the named slot. */
  slot?: string
  /** A value that is prose: it wraps instead of being cut to one line, which hides its end. */
  wrap?: boolean
}

defineProps<{ rows: KVRow[] }>()
</script>

<template>
  <div class="kv">
    <template
      v-for="row in rows"
      :key="row.k"
    >
      <span class="k">{{ row.k }}</span>
      <span
        class="v"
        :class="{ mono: row.mono, muted: row.muted, wrap: row.wrap }"
      >
        <slot
          v-if="row.slot"
          :name="row.slot"
        />
        <template v-else-if="row.v">{{ row.v }}</template>
        <span
          v-else
          class="faint"
        >—</span>
      </span>
    </template>
  </div>
</template>

<style scoped>
.kv { display: grid; grid-template-columns: auto 1fr; gap: var(--space-2-5) var(--space-4); align-items: baseline; }
.k { font-family: var(--font-cond); font-size: var(--text-micro); text-transform: uppercase; letter-spacing: var(--tracking-caps-tight); color: var(--fg-faint); white-space: nowrap; }
.v { font-size: var(--text-sm); color: var(--fg); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.v.mono { font-family: var(--font-mono); font-size: var(--text-sm); }
.v.muted { color: var(--fg-muted); }
.v.wrap { white-space: normal; overflow-wrap: anywhere; }
.faint { color: var(--fg-faint); }
</style>
