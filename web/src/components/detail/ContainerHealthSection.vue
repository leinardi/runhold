<!--
  - This file is part of Runhold.
  -
  - Copyright (c) 2026 Roberto Leinardi
  -
  - Runhold is free software: you can redistribute it and/or modify
  - it under the terms of the GNU General Public License as published by
  - the Free Software Foundation, either version 3 of the License, or
  - (at your option) any later version.
  -
  - Runhold is distributed in the hope that it will be useful,
  - but WITHOUT ANY WARRANTY; without even the implied warranty of
  - MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
  - GNU General Public License for more details.
  -
  - You should have received a copy of the GNU General Public License
  - along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
  -->

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import { ChevronDown, ChevronRight, HeartPulse } from '@lucide/vue'
import { agentReadKeys } from '@/api/agentReads'
import { getContainerHealth } from '@/api/containers'
import { formatDateTime } from '@/composables/useTimeFormat'
import Section from '@/components/detail/Section.vue'
import { Skeleton } from '@/components/ui/skeleton'

// The probes are read from the node only once the operator opens the section: each read is an
// agent round trip, and the inventory carries the health status alone, never a probe's output.
const props = defineProps<{ containerId: string }>()

const { t } = useI18n()

const open = ref(false)
const { data, isPending, isError, refetch } = useQuery({
  queryKey: computed(() => agentReadKeys.healthContainer(props.containerId)),
  queryFn: ({ signal }) => getContainerHealth(props.containerId, signal),
  enabled: open,
  // A probe runs every few seconds, so a cached answer is stale the moment it lands.
  staleTime: 0,
})

// Newest first: the probe that explains the current status is the last one Docker ran.
const probes = computed(() => [...(data.value?.probes ?? [])].reverse())

function toggle() {
  open.value = !open.value
  if (open.value && data.value) void refetch()
}
</script>

<template>
  <Section :title="t('containers.detail.sections.healthcheck')">
    <template #icon>
      <HeartPulse :size="16" />
    </template>
    <button
      type="button"
      class="link-btn"
      :aria-expanded="open"
      aria-controls="container-health-probes"
      @click="toggle"
    >
      <component
        :is="open ? ChevronDown : ChevronRight"
        :size="14"
      />
      {{ open ? t('containers.detail.healthcheck.hide') : t('containers.detail.healthcheck.show') }}
    </button>
    <div
      v-if="open"
      id="container-health-probes"
      class="hc-body"
    >
      <div
        v-if="isPending"
        class="hc-loading"
        :aria-label="t('containers.detail.healthcheck.loading')"
      >
        <Skeleton class="hc-skel" />
        <Skeleton class="hc-skel" />
      </div>
      <p
        v-else-if="isError"
        class="hc-note hc-note--err"
        role="alert"
      >
        {{ t('containers.detail.healthcheck.error') }}
      </p>
      <p
        v-else-if="probes.length === 0"
        class="hc-note"
      >
        {{ t('containers.detail.healthcheck.empty') }}
      </p>
      <ol
        v-else
        class="hc-probes"
      >
        <li
          v-for="(probe, index) in probes"
          :key="(probe.start ?? '') + index"
          class="hc-probe"
        >
          <div class="hc-meta">
            <span
              class="hc-exit mono"
              :class="probe.exitCode === 0 ? 'ok' : 'bad'"
            >{{ t('containers.detail.healthcheck.exitCode', { code: probe.exitCode ?? '—' }) }}</span>
            <span class="hc-time mono">{{ formatDateTime(probe.end ?? probe.start) }}</span>
          </div>
          <pre
            v-if="probe.output"
            class="hc-output mono"
          >{{ probe.output }}</pre>
          <p
            v-if="probe.truncated"
            class="hc-cut"
          >
            {{ t('containers.detail.healthcheck.truncated') }}
          </p>
        </li>
      </ol>
    </div>
  </Section>
</template>

<style scoped>
.hc-body { margin-top: var(--space-3); }
.hc-loading { display: flex; flex-direction: column; gap: var(--space-2); }
.hc-skel { height: var(--space-6); }
.hc-note { margin: 0; color: var(--fg-subtle); font-size: var(--text-sm); }
.hc-note--err { color: var(--danger-fg); }
.hc-probes { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--space-3); }
.hc-meta { display: flex; align-items: center; gap: var(--space-3); font-size: var(--text-caption); }
.hc-exit.ok { color: var(--ok-fg); }
.hc-exit.bad { color: var(--danger-fg); }
.hc-time { color: var(--fg-subtle); }
.hc-output { margin: var(--space-1-5) 0 0; padding: var(--space-2) var(--space-2-5); background: var(--surface-1); border: 1px solid var(--border-subtle); border-radius: var(--radius-md); font-size: var(--text-caption); white-space: pre-wrap; word-break: break-word; max-height: calc(var(--space-6) * 8); overflow: auto; }
.hc-cut { margin: var(--space-1) 0 0; color: var(--fg-faint); font-size: var(--text-caption); }
</style>
