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
  gap: 10px;
  padding: 9px 15px;
  border-bottom: 1px solid var(--border-subtle);
  font-family: var(--font-cond);
  font-size: 10.5px;
  font-weight: 700;
  letter-spacing: 0.06em;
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
