<script setup lang="ts">
import { Boxes, Container, Radio, Server } from '@lucide/vue'
import { useI18n } from 'vue-i18n'

defineProps<{
  nodeCount: number
  workloadCount: number
  runningContainers: number
  totalContainers: number
  onlineAgents: number
  totalAgents: number
}>()

const { t } = useI18n()
</script>

<template>
  <div
    class="inv-strip"
    aria-label="Inventory"
  >
    <div class="inv-item">
      <span class="ik">
        <Server
          :size="13"
          aria-hidden="true"
        />{{ t('nodes.page.heading') }}
      </span>
      <span class="iv">{{ nodeCount }}</span>
    </div>

    <div class="inv-item">
      <span class="ik">
        <Boxes
          :size="13"
          aria-hidden="true"
        />{{ t('workloads.page.heading') }}
      </span>
      <span class="iv">{{ workloadCount }}</span>
    </div>

    <div class="inv-item">
      <span class="ik">
        <Container
          :size="13"
          aria-hidden="true"
        />{{ t('containers.page.heading') }}
      </span>
      <span class="iv">{{ runningContainers }} / {{ totalContainers }}</span>
    </div>

    <div class="inv-item">
      <span class="ik">
        <Radio
          :size="13"
          aria-hidden="true"
        />{{ t('common.field.agents') }}
      </span>
      <span class="iv">{{ onlineAgents }} / {{ totalAgents }}</span>
    </div>
  </div>
</template>

<style scoped>
.inv-strip {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(130px, 1fr));
  gap: var(--space-2-5);
  margin-bottom: var(--space-6);
  max-width: 680px;
}

.inv-item {
  display: flex;
  flex-direction: column;
  gap: var(--space-1-5);
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  padding: var(--space-3) var(--space-3-5);
}

.inv-item .ik {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
}

.inv-item .iv {
  font-family: var(--font-mono);
  font-size: var(--text-xl);
  font-weight: var(--weight-semibold);
  font-variant-numeric: tabular-nums;
  color: var(--fg);
  line-height: 1.1;
}
</style>
