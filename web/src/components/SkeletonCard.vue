<script setup lang="ts">
defineProps<{
  rows?: number
}>()

const defaultRows = 3
</script>

<template>
  <div
    class="skeleton-card"
    aria-hidden="true"
  >
    <div class="skeleton-card__header">
      <div class="skeleton skeleton--title" />
      <div class="skeleton skeleton--badge" />
    </div>
    <div class="skeleton-card__body">
      <div
        v-for="i in (rows ?? defaultRows)"
        :key="i"
        class="skeleton skeleton--line"
        :style="{ width: `${70 + (i % 3) * 10}%` }"
      />
    </div>
  </div>
</template>

<style scoped>
.skeleton-card {
  background: var(--surface-2);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  padding: var(--space-3-5) var(--space-4) var(--space-3);
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
}

.skeleton-card__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-3);
}

.skeleton-card__body {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}

.skeleton {
  background: linear-gradient(
    90deg,
    var(--surface-3) 25%,
    var(--surface-4, var(--surface-2)) 50%,
    var(--surface-3) 75%
  );
  background-size: 200% 100%;
  animation: shimmer 1.4s var(--ease-out) infinite;
  border-radius: var(--radius-md);
}

.skeleton--title {
  height: 16px;
  width: 45%;
}

.skeleton--badge {
  height: 20px;
  width: 72px;
  border-radius: var(--radius-full);
}

.skeleton--line {
  height: 12px;
}

@keyframes shimmer {
  0% { background-position: 200% 0; }
  100% { background-position: -200% 0; }
}

@media (prefers-reduced-motion: reduce) {
  .skeleton {
    animation: none;
  }
}
</style>
