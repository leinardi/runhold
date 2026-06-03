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
  gap: var(--space-2-5);
  background: var(--danger-bg);
  border-bottom: 1px solid var(--danger-border);
  color: var(--danger-fg);
  padding: var(--space-2) var(--space-6);
  font-size: var(--text-caption);
}

.error-banner__detail {
  margin-left: auto;
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  color: var(--fg-muted);
}
</style>
