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
        <tr v-for="(m, i) in mounts" :key="i">
          <td>{{ m.type ?? '—' }}</td>
          <td class="mono wrap">{{ m.src ?? '—' }}</td>
          <td class="mono wrap">{{ m.dest ?? '—' }}</td>
          <td><span class="rwflag" :class="m.ro ? 'ro' : 'rw'">{{ m.ro ? t('detail.mounts.ro') : t('detail.mounts.rw') }}</span></td>
        </tr>
      </tbody>
    </table>
  </template>
  <p v-else class="spec-empty">{{ empty ?? t('detail.empty.noMounts') }}</p>
</template>

<style scoped>
.mono { font-family: var(--font-mono); font-size: var(--text-caption); }
.wrap { overflow-wrap: anywhere; white-space: normal; }
</style>
