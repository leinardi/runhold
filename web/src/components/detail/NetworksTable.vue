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
        <tr v-for="(n, i) in networks" :key="i">
          <td>{{ n.name }}</td>
          <td class="mono">{{ n.ip ?? '—' }}</td>
        </tr>
      </tbody>
    </table>
  </template>
  <p v-else class="spec-empty">{{ empty ?? t('detail.empty.noNetworks') }}</p>
</template>

<style scoped>
.mono { font-family: var(--font-mono); font-size: var(--text-caption); }
</style>
