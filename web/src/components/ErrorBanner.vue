<script setup lang="ts">
import { AlertTriangle } from '@lucide/vue'

defineProps<{
  message: string
}>()
</script>

<template>
  <div
    class="error-banner"
    role="alert"
    aria-live="assertive"
  >
    <AlertTriangle
      :size="16"
      :stroke-width="2"
      aria-hidden="true"
    />
    <span>{{ message }}</span>
  </div>
</template>

<style scoped>
.error-banner {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  background: var(--danger-bg);
  border: 1px solid var(--danger-border);
  color: var(--danger);
  border-radius: var(--radius-md);
  padding: 10px var(--space-4);
  font-size: var(--text-sm);
  font-weight: 500;
}
</style>
