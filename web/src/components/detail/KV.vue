<script setup lang="ts">
interface KVRow {
  k: string
  v?: string | null
  mono?: boolean
  muted?: boolean
}

defineProps<{ rows: KVRow[] }>()
</script>

<template>
  <div class="kv">
    <template v-for="row in rows" :key="row.k">
      <span class="k">{{ row.k }}</span>
      <span class="v" :class="{ mono: row.mono, muted: row.muted }">
        <template v-if="row.v">{{ row.v }}</template>
        <span v-else class="faint">—</span>
      </span>
    </template>
  </div>
</template>

<style scoped>
.kv { display: grid; grid-template-columns: auto 1fr; gap: var(--space-2-5) var(--space-4); align-items: baseline; }
.k { font-family: var(--font-cond); font-size: var(--text-micro); text-transform: uppercase; letter-spacing: var(--tracking-caps-tight); color: var(--fg-faint); white-space: nowrap; }
.v { font-size: var(--text-sm); color: var(--fg); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.v.mono { font-family: var(--font-mono); font-size: var(--text-caption); }
.v.muted { color: var(--fg-muted); }
.faint { color: var(--fg-faint); }
</style>
