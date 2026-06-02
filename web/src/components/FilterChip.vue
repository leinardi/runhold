<script setup lang="ts">
defineProps<{
  active?: boolean
  count?: number
}>()

defineEmits<{
  click: []
}>()
</script>

<template>
  <button
    class="filter-chip"
    :class="{ 'filter-chip--active': active }"
    :aria-pressed="active"
    @click="$emit('click')"
  >
    <slot />
    <span
      v-if="count !== undefined"
      class="filter-chip__count"
    >{{ count }}</span>
  </button>
</template>

<style scoped>
.filter-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 30px;
  padding: 0 12px;
  font-size: 12.5px;
  font-weight: 600;
  border-radius: var(--radius-full);
  border: 1px solid var(--border-default);
  background: var(--surface-2);
  color: var(--fg-muted);
  cursor: pointer;
  transition:
    background var(--dur-fast) var(--ease-out),
    color var(--dur-fast) var(--ease-out),
    border-color var(--dur-fast) var(--ease-out);
}

.filter-chip:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.filter-chip--active {
  background: var(--primary-bg);
  border-color: var(--primary-border);
  color: var(--primary);
}

.filter-chip:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 0;
}

.filter-chip__count {
  font-family: var(--font-mono);
  font-size: 11px;
  font-weight: 600;
  opacity: 0.8;
}
</style>
