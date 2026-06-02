<script setup lang="ts">
import { computed } from 'vue'
import { Server } from '@lucide/vue'
import type { Node } from '@/api/nodes'
import AgentPill from './AgentPill.vue'

const props = defineProps<{
  node: Node
}>()

const isLeader = computed(() => props.node.manager_status === 'leader')

function formatBytes(bytes: number | null | undefined): string {
  if (!bytes) return '—'
  const gb = bytes / 1_073_741_824
  return `${gb.toFixed(1)} GB`
}
</script>

<template>
  <article class="ncard">
    <header class="ncard__header">
      <div class="ncard__icon">
        <Server
          :size="18"
          :stroke-width="1.75"
          aria-hidden="true"
        />
      </div>
      <div class="ncard__meta">
        <RouterLink
          :to="`/nodes/${node.node_id}`"
          class="ncard__name"
        >
          {{ node.hostname }}
        </RouterLink>
        <div class="ncard__chips">
          <span
            v-if="isLeader"
            class="ncard__leader"
          >Leader</span>
          <span class="ncard__role">{{ node.role }}</span>
        </div>
      </div>
      <AgentPill
        v-if="node.agent_status"
        :status="node.agent_status"
      />
    </header>

    <dl class="ncard__stats">
      <dt>OS</dt>
      <dd>{{ node.os }}</dd>
      <dt>Engine</dt>
      <dd>{{ node.engine_version }}</dd>
      <dt>CPUs</dt>
      <dd>{{ node.cpu_count ?? '—' }}</dd>
      <dt>Memory</dt>
      <dd>{{ formatBytes(node.mem_bytes) }}</dd>
    </dl>

    <footer class="ncard__footer">
      <span
        class="ncard__status"
        :class="`ncard__status--${node.status}`"
      >{{ node.status }}</span>
      <RouterLink
        :to="`/nodes/${node.node_id}`"
        class="ncard__btn"
      >
        Open
      </RouterLink>
    </footer>
  </article>
</template>

<style scoped>
.ncard {
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  padding: var(--space-4);
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  transition: border-color var(--dur-fast) var(--ease-out);
}

.ncard:hover { border-color: var(--border-default); }

.ncard__header {
  display: flex;
  align-items: flex-start;
  gap: var(--space-3);
}

.ncard__icon {
  width: 32px;
  height: 32px;
  background: var(--surface-3);
  border-radius: var(--radius-md);
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--fg-muted);
  flex-shrink: 0;
}

.ncard__meta {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.ncard__name {
  font-size: var(--text-sm);
  font-weight: 600;
  color: var(--fg);
  text-decoration: none;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ncard__name:hover { color: var(--primary); }

.ncard__chips {
  display: flex;
  gap: var(--space-2);
  align-items: center;
}

.ncard__leader {
  font-size: 10px;
  font-weight: 700;
  letter-spacing: 0.05em;
  background: var(--primary-bg);
  border: 1px solid var(--primary-border);
  color: var(--primary);
  border-radius: var(--radius-xs);
  padding: 1px 5px;
}

.ncard__role {
  font-size: var(--text-xs);
  color: var(--fg-faint);
  text-transform: capitalize;
}

.ncard__stats {
  display: grid;
  grid-template-columns: auto 1fr auto 1fr;
  gap: 4px var(--space-3);
  margin: 0;
  font-size: var(--text-xs);
  border-top: 1px solid var(--border-subtle);
  padding-top: var(--space-3);
}

.ncard__stats dt { color: var(--fg-faint); }
.ncard__stats dd { color: var(--fg); margin: 0; }

.ncard__footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  border-top: 1px solid var(--border-subtle);
  padding-top: var(--space-3);
}

.ncard__status {
  font-size: var(--text-xs);
  font-weight: 500;
  text-transform: capitalize;
  border-radius: var(--radius-full);
  padding: 2px 8px;
  border: 1px solid transparent;
}

.ncard__status--ready {
  background: var(--ok-bg);
  border-color: var(--ok-border);
  color: var(--ok);
}

.ncard__status--down,
.ncard__status--disconnected {
  background: var(--danger-bg);
  border-color: var(--danger-border);
  color: var(--danger);
}

.ncard__status--unknown {
  background: var(--surface-3);
  border-color: var(--border-default);
  color: var(--fg-muted);
}

.ncard__btn {
  font-size: var(--text-xs);
  font-weight: 500;
  color: var(--fg-muted);
  text-decoration: none;
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  padding: 4px 10px;
  transition: background var(--dur-fast) var(--ease-out);
}

.ncard__btn:hover {
  background: var(--surface-3);
  color: var(--fg);
}
</style>
