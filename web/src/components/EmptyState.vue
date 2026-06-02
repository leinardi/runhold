<script setup lang="ts">
import type { Component } from 'vue'

defineProps<{
  icon?: Component
  heading: string
  body?: string
  ctaLabel?: string
  ctaTo?: string
}>()

const emit = defineEmits<{
  cta: []
}>()
</script>

<template>
  <div class="empty-state">
    <component
      :is="icon"
      v-if="icon"
      class="empty-state__icon"
      :size="40"
      :stroke-width="1.5"
      aria-hidden="true"
    />
    <p class="empty-state__heading">
      {{ heading }}
    </p>
    <p
      v-if="body"
      class="empty-state__body"
    >
      {{ body }}
    </p>
    <RouterLink
      v-if="ctaLabel && ctaTo"
      :to="ctaTo"
      class="empty-state__cta"
    >
      {{ ctaLabel }}
    </RouterLink>
    <button
      v-else-if="ctaLabel"
      class="empty-state__cta"
      @click="emit('cta')"
    >
      {{ ctaLabel }}
    </button>
  </div>
</template>

<style scoped>
.empty-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: var(--space-3);
  padding: var(--space-10, 64px) var(--space-6);
  text-align: center;
}

.empty-state__icon {
  color: var(--fg-faint);
}

.empty-state__heading {
  font-size: var(--text-base);
  font-weight: 600;
  color: var(--fg);
  margin: 0;
}

.empty-state__body {
  font-size: var(--text-sm);
  color: var(--fg-muted);
  margin: 0;
  max-width: 400px;
}

.empty-state__cta {
  font-size: var(--text-sm);
  font-weight: 500;
  color: var(--primary);
  text-decoration: none;
  border: 1px solid var(--primary-border);
  border-radius: var(--radius-md);
  padding: 6px 14px;
  margin-top: var(--space-2);
  transition: background var(--dur-fast) var(--ease-out);
}

.empty-state__cta:hover {
  background: var(--primary-bg);
}
</style>
