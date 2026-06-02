<script setup lang="ts">
import { CloudOff } from '@lucide/vue'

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
    <CloudOff
      :size="15"
      :stroke-width="1.75"
      aria-hidden="true"
    />
    <span>{{ message }}</span>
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
  font-weight: 500;
}
</style>
