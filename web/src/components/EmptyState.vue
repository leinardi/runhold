<script setup lang="ts">
withDefaults(defineProps<{
  heading: string
  body?: string
  ctaLabel?: string
  ctaTo?: string
  variant?: 'card' | 'plain'
}>(), {
  body: undefined,
  ctaLabel: undefined,
  ctaTo: undefined,
  variant: 'card',
})

const emit = defineEmits<{
  cta: []
}>()
</script>

<template>
  <div
    class="empty-state"
    :class="{ 'empty-state--card': variant === 'card' }"
  >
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
      type="button"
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
  gap: var(--space-2-5);
  padding: var(--space-12) var(--space-6);
  text-align: center;
}

.empty-state--card {
  background: var(--surface-2);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
}

.empty-state__tile {
  width: 46px;
  height: 46px;
  flex: none;
  border-radius: var(--radius-lg);
  background: var(--surface-3);
  border: 1px solid var(--border-subtle);
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--fg-subtle);
}

.empty-state__heading {
  font-size: var(--text-base);
  font-weight: var(--weight-semibold);
  color: var(--fg);
  margin: 0;
}

.empty-state__body {
  font-size: var(--text-sm);
  color: var(--fg-muted);
  margin: 0;
  max-width: 420px;
  line-height: 1.55;
}

.empty-state__cta {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-family: var(--font-sans);
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
  color: var(--fg);
  text-decoration: none;
  background: var(--surface-3);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  min-height: 28px;
  padding: 0 var(--space-2-5);
  margin-top: var(--space-1);
  transition:
    background var(--dur-fast) var(--ease-out),
    border-color var(--dur-fast) var(--ease-out);
}

.empty-state__cta:hover {
  background: var(--surface-4);
}

.empty-state__cta:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 2px;
}
</style>
