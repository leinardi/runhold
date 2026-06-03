<script setup lang="ts">
type PillVariant = 'ok' | 'warn' | 'danger' | 'info' | 'neutral' | 'offline' | 'release'

withDefaults(defineProps<{
  variant?: PillVariant
  pulse?: boolean
}>(), {
  variant: 'neutral',
  pulse: false,
})
</script>

<template>
  <span
    class="pill"
    :class="`pill--${variant}`"
  >
    <span
      class="pill__dot"
      :class="{ 'pill__dot--pulse': pulse }"
      aria-hidden="true"
    />
    <slot />
  </span>
</template>

<style scoped>
.pill {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: 21px;
  padding: 0 var(--space-2-5) 0 var(--space-2);
  border-radius: var(--radius-full);
  font-family: var(--font-cond);
  font-weight: var(--weight-semibold);
  font-size: var(--text-nano);
  letter-spacing: var(--tracking-caps-tight);
  text-transform: uppercase;
  border: 1px solid;
  white-space: nowrap;
}

.pill__dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
}

.pill--ok {
  background: var(--ok-bg);
  border-color: var(--ok-border);
  color: var(--ok-fg);
}
.pill--ok .pill__dot { background: var(--ok); }

.pill--warn {
  background: var(--warn-bg);
  border-color: var(--warn-border);
  color: var(--warn-fg);
}
.pill--warn .pill__dot { background: var(--warn); }

.pill--danger {
  background: var(--danger-bg);
  border-color: var(--danger-border);
  color: var(--danger-fg);
}
.pill--danger .pill__dot { background: var(--danger); }

.pill--info {
  background: var(--info-bg);
  border-color: var(--info-border);
  color: var(--info-fg);
}
.pill--info .pill__dot { background: var(--info); }

.pill--neutral {
  background: var(--surface-3);
  border-color: var(--border-default);
  color: var(--fg-muted);
}
.pill--neutral .pill__dot { background: var(--fg-faint); }

.pill--offline {
  background: var(--surface-3);
  border-color: var(--border-default);
  color: var(--fg-muted);
}
.pill--offline .pill__dot {
  background: transparent;
  border: 1.5px solid var(--fg-faint);
}

.pill--release {
  background: var(--info-bg);
  border-color: var(--info-border);
  color: var(--info-fg);
}
.pill--release .pill__dot { background: var(--info); }

@keyframes pulse {
  0%, 100% { opacity: 1; }
  50% { opacity: 0.4; }
}

.pill__dot--pulse {
  animation: pulse 2s ease-in-out infinite;
}
</style>
