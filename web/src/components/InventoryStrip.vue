<script setup lang="ts">
import { Boxes, Container, Radio, Server } from '@lucide/vue'

defineProps<{
  nodeCount: number
  workloadCount: number
  runningContainers: number
  totalContainers: number
  onlineAgents: number
  totalAgents: number
}>()
</script>

<template>
  <div
    class="inv-strip"
    aria-label="Inventory"
  >
    <span class="inv-item">
      <Server
        :size="14"
        class="inv-item__icon"
        aria-hidden="true"
      />
      <span class="inv-item__value">{{ nodeCount }}</span>
      <span class="inv-item__label">Nodes</span>
    </span>

    <span
      class="inv-sep"
      aria-hidden="true"
    />

    <span class="inv-item">
      <Boxes
        :size="14"
        class="inv-item__icon"
        aria-hidden="true"
      />
      <span class="inv-item__value">{{ workloadCount }}</span>
      <span class="inv-item__label">Workloads</span>
    </span>

    <span
      class="inv-sep"
      aria-hidden="true"
    />

    <span class="inv-item">
      <Container
        :size="14"
        class="inv-item__icon"
        aria-hidden="true"
      />
      <span class="inv-item__value">{{ runningContainers }} / {{ totalContainers }}</span>
      <span class="inv-item__label">Healthy containers</span>
    </span>

    <span
      class="inv-sep"
      aria-hidden="true"
    />

    <span class="inv-item">
      <Radio
        :size="14"
        class="inv-item__icon"
        aria-hidden="true"
      />
      <span class="inv-item__value">{{ onlineAgents }} / {{ totalAgents }}</span>
      <span class="inv-item__label">Agents online</span>
    </span>
  </div>
</template>

<style scoped>
.inv-strip {
  display: flex;
  align-items: center;
  gap: 18px;
  padding: 12px 16px;
  margin-bottom: 22px;
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  line-height: normal;
}

.inv-item {
  display: inline-flex;
  align-items: baseline;
  gap: 7px;
  white-space: nowrap;
}

.inv-item__icon {
  color: var(--fg-faint);
  align-self: center;
}

.inv-item__value {
  font-family: var(--font-mono);
  font-size: 18px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  color: var(--fg);
}

.inv-item__label {
  font-size: 12.5px;
  color: var(--fg-subtle);
}

.inv-sep {
  width: 1px;
  height: 22px;
  background: var(--border-subtle);
  flex-shrink: 0;
}
</style>
