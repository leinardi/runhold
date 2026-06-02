<script setup lang="ts">
import type { Component } from 'vue'

defineProps<{
  icon: Component
  variant: 'info' | 'neutral'
  name: string
  detail: string
  actionLabel: string
  actionVariant?: 'primary' | 'ghost'
}>()

defineEmits<{
  action: []
}>()
</script>

<template>
  <div class="maint-opp">
    <span
      class="mo-ic"
      :class="variant"
      aria-hidden="true"
    >
      <component
        :is="icon"
        :size="16"
        :stroke-width="1.75"
      />
    </span>
    <span class="mo-main">
      <span class="mo-main__nm">{{ name }}</span>
      <span class="mo-main__dt">{{ detail }}</span>
    </span>
    <button
      class="mo-action"
      :class="actionVariant === 'primary' ? 'mo-action--primary' : 'mo-action--ghost'"
      @click="$emit('action')"
    >
      {{ actionLabel }}
    </button>
  </div>
</template>

<style scoped>
.maint-opp {
  display: flex;
  align-items: center;
  gap: 13px;
  padding: 13px 15px;
  border-bottom: 1px solid var(--border-subtle);
}

.maint-opp:last-child {
  border-bottom: none;
}

.mo-ic {
  width: 32px;
  height: 32px;
  flex: none;
  border-radius: var(--radius-md);
  display: flex;
  align-items: center;
  justify-content: center;
}

.mo-ic.info {
  background: var(--info-bg);
  color: var(--info-fg);
  border: 1px solid var(--info-border);
}

.mo-ic.neutral {
  background: var(--surface-3);
  color: var(--fg-subtle);
  border: 1px solid var(--border-subtle);
}

.mo-main {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.mo-main__nm {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--fg);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mo-main__dt {
  font-size: 12px;
  color: var(--fg-subtle);
}

.mo-action {
  height: 28px;
  padding: 0 12px;
  border-radius: var(--radius-md);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  transition:
    background var(--dur-fast) var(--ease-out),
    color var(--dur-fast) var(--ease-out);
}

.mo-action--primary {
  background: var(--primary);
  color: var(--primary-fg);
  border: 1px solid var(--primary);
}

.mo-action--primary:hover {
  background: var(--primary-hover, var(--primary));
  opacity: 0.9;
}

.mo-action--ghost {
  background: transparent;
  color: var(--fg-muted);
  border: 1px solid var(--border-default);
}

.mo-action--ghost:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.mo-action:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 0;
}
</style>
