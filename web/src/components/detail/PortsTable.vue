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
        <tr v-for="(p, i) in ports" :key="i">
          <td class="mono">{{ p.published ?? '—' }}</td>
          <td class="mono">{{ p.target ?? '—' }}</td>
          <td class="mono">{{ p.proto ?? '—' }}</td>
        </tr>
      </tbody>
    </table>
  </template>
  <p v-else class="spec-empty">{{ empty ?? t('detail.empty.noPorts') }}</p>
</template>

<style scoped>
.mono { font-family: var(--font-mono); font-size: var(--text-caption); }
</style>
