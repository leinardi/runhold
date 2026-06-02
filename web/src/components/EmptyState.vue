<script setup lang="ts">
defineProps<{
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
    <div
      v-if="$slots.icon"
      class="empty-state__tile"
      aria-hidden="true"
    >
      <slot name="icon" />
    </div>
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
  gap: 10px;
  padding: 40px var(--space-6);
  text-align: center;
}

.empty-state__tile {
  width: 46px;
  height: 46px;
  border-radius: var(--radius-lg);
  background: var(--surface-3);
  border: 1px solid var(--border-subtle);
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--fg-subtle);
}

.empty-state__heading {
  font-size: 14px;
  font-weight: 600;
  color: var(--fg);
  margin: 0;
}

.empty-state__body {
  font-size: 13px;
  color: var(--fg-subtle);
  margin: 0;
  max-width: 420px;
  line-height: 1.55;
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
