<script setup lang="ts">
defineProps<{
  compact?: boolean
}>()
</script>

<template>
  <div
    class="act-head"
    :class="{ 'act-head--compact': compact }"
    aria-hidden="true"
  >
    <span>When</span>
    <span />
    <span>Actor</span>
    <span>Action</span>
    <span>Target</span>
    <span>Detail</span>
    <span v-if="!compact" />
  </div>
</template>

<style scoped>
.act-head {
  display: grid;
  grid-template-columns: 150px 26px 84px 168px 180px 1fr auto;
  align-items: center;
  gap: var(--space-2-5);
  padding: var(--density-cell-padding-y) var(--space-4);
  border-bottom: 1px solid var(--border-subtle);
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  font-weight: var(--weight-bold);
  letter-spacing: var(--tracking-caps-tight);
  text-transform: uppercase;
  color: var(--fg-faint);
}

.act-head--compact {
  grid-template-columns: 150px 26px 84px 168px 180px 1fr;
}

@media (max-width: 768px) {
  .act-head {
    display: none;
  }
}
</style>
