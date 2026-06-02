<script setup lang="ts">
import { CloudOff } from '@lucide/vue'

defineProps<{
  message: string
  detail?: string
}>()
</script>

<template>
  <div
    class="error-banner"
    role="alert"
    aria-live="assertive"
  >
    <CloudOff
      :size="15"
      :stroke-width="1.75"
      aria-hidden="true"
    />
    <span>{{ message }}</span>
    <span
      v-if="detail"
      class="error-banner__detail"
    >{{ detail }}</span>
  </div>
</template>

<style scoped>
.error-banner {
  display: flex;
  align-items: center;
  gap: 9px;
  background: var(--danger-bg);
  border-bottom: 1px solid var(--danger-border);
  color: var(--danger-fg);
  padding: 7px 22px;
  font-size: 12.5px;
}

.error-banner__detail {
  margin-left: auto;
  font-family: var(--font-mono);
  font-size: 11.5px;
  color: var(--fg-muted);
}
</style>
