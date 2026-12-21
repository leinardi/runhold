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

<!--
  JobScopeSection — the job detail's Scope & targets card: what the job acts on, where, what its
  policy leaves alone and what a run does (maintenance.md, Job detail).
-->

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { Crosshair, WifiOff } from '@lucide/vue'
import type { Job, JobTargetNode } from '@/api/maintenance'
import { unreachableTargetNodes } from '@/lib/maintenanceOutcome'
import { joinNames, joinSentences } from '@/lib/punctuation'
import Section from '@/components/detail/Section.vue'
import KV from '@/components/detail/KV.vue'

const props = defineProps<{ job: Job }>()

const { t } = useI18n()
const router = useRouter()

type LabelSelector = NonNullable<Job['scope']['swarmServices']>

function pairs(labels: Record<string, string>): string {
  return Object.entries(labels).map(([key, value]) => `${key}=${value}`).join(', ')
}

// A selector as the config states it: what it takes, narrowed by the labels it requires and the
// ones it refuses.
function selectorText(base: string, selector: Pick<LabelSelector, 'includeLabels' | 'excludeLabels'>): string {
  return joinSentences([
    base,
    Object.keys(selector.includeLabels).length ? t('maintenance.detail.scope.where', { labels: pairs(selector.includeLabels) }) : null,
    Object.keys(selector.excludeLabels).length ? t('maintenance.detail.scope.except', { labels: pairs(selector.excludeLabels) }) : null,
  ])
}

function unfiltered(selector: LabelSelector | undefined): boolean {
  return !!selector && !Object.keys(selector.includeLabels).length && !Object.keys(selector.excludeLabels).length
}

const scopeText = computed(() => {
  const { swarmServices, composeContainers, nodes } = props.job.scope
  if (props.job.type === 'prune' && nodes) {
    return selectorText(nodes.all ? t('maintenance.detail.scope.allNodes') : joinNames(nodes.nodeIds), nodes)
  }
  if (props.job.type === 'scan' || (unfiltered(swarmServices) && unfiltered(composeContainers))) {
    return t('maintenance.detail.scope.allWorkloads')
  }
  const kinds: string[] = []
  if (swarmServices) kinds.push(selectorText(t('maintenance.detail.scope.swarmServices'), swarmServices))
  if (composeContainers) kinds.push(selectorText(t('maintenance.detail.scope.composeWorkloads'), composeContainers))
  return kinds.join(' · ')
})

const offline = computed(() => new Set(unreachableTargetNodes(props.job)))

// Policy keys shown in the config file's own spelling (snake_case), not the camelCase JSON
// field name — operators read these against the config, not the API response.
const POLICY_BOOL_KEYS = [
  ['containers', 'containers'],
  ['networks', 'networks'],
  ['images', 'images'],
  ['buildCache', 'build_cache'],
  ['allImages', 'all_images'],
  ['volumes', 'volumes'],
] as const

// fallow-ignore-next-line complexity
function prunePolicyRows(policy: Job['prunePolicy']) {
  if (!policy) return []
  const rows: { k: string; v: string; mono: boolean; wrap: boolean }[] = [
    {
      k: t('maintenance.detail.policy.until.label'),
      v: policy.until
        ? `until=${policy.until} — ${t('maintenance.detail.policy.until.onGloss', { value: policy.until })}`
        : `until=— — ${t('maintenance.detail.policy.until.offGloss')}`,
      mono: true,
      wrap: true,
    },
  ]
  for (const [field, configKey] of POLICY_BOOL_KEYS) {
    const value = policy[field]
    // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
    const label = t(`maintenance.detail.policy.${field}.label`)
    // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
    const gloss = t(`maintenance.detail.policy.${field}.${value ? 'onGloss' : 'offGloss'}`)
    rows.push({ k: label, v: `${configKey}=${value} — ${gloss}`, mono: true, wrap: true })
  }
  return rows
}

const nodesRow = computed(() => (props.job.targetNodes.length ? [{ k: t('maintenance.detail.fields.nodes'), slot: 'nodes' }] : []))

const rows = computed(() => {
  const job = props.job
  if (job.type === 'prune') {
    return [
      // Every text row wraps: each is a sentence, and on a phone a one-line cut hid its end.
      { k: t('maintenance.detail.fields.targets'), v: scopeText.value, wrap: true },
      ...nodesRow.value,
      ...prunePolicyRows(job.prunePolicy),
      { k: t('maintenance.detail.fields.neverTouched'), v: t('maintenance.detail.fields.neverTouchedValue'), wrap: true },
    ]
  }
  const isScan = job.type === 'scan'
  return [
    { k: t('maintenance.detail.fields.scope'), v: scopeText.value, wrap: true },
    ...(job.workloadCount == null
      ? []
      : [{
          k: t('maintenance.detail.fields.workloads'),
          // Pluralised on the node count, the noun the plural belongs to: "18 across 1 node".
          v: t('maintenance.detail.fields.workloadsValue', { workloads: job.workloadCount, count: job.targetNodes.length }, job.targetNodes.length),
          mono: true,
        }]),
    ...nodesRow.value,
    {
      k: t('maintenance.detail.fields.policyExclusions'),
      v: isScan ? t('maintenance.detail.fields.policyExclusionsScan') : t('maintenance.detail.fields.policyExclusionsRefresh'),
      wrap: true,
    },
    {
      k: isScan ? t('maintenance.detail.fields.whatRun') : t('maintenance.detail.fields.whatRefresh'),
      v: isScan ? t('maintenance.detail.fields.whatRunScan') : t('maintenance.detail.fields.whatRunRefresh'),
      wrap: true,
    },
  ]
})

function openNode(node: JobTargetNode) {
  if (node.nodeId) void router.push(`/nodes/${node.nodeId}`)
}
</script>

<template>
  <Section :title="t('maintenance.detail.sections.scope')">
    <template #icon>
      <Crosshair :size="16" />
    </template>
    <KV :rows="rows">
      <template #nodes>
        <span class="nodechips">
          <component
            :is="node.nodeId ? 'button' : 'span'"
            v-for="node in job.targetNodes"
            :key="node.nodeId || node.agentId"
            class="nodechip"
            :class="{ clickable: !!node.nodeId }"
            @click="openNode(node)"
          >
            {{ node.hostname }}<WifiOff
              v-if="offline.has(node)"
              :size="11"
              class="offline-mark"
              aria-hidden="true"
            />
          </component>
        </span>
      </template>
    </KV>
  </Section>
</template>

<style scoped>
.nodechips {
  flex-wrap: wrap;
}

.nodechip.clickable {
  background: var(--surface-1);
  cursor: pointer;
}

.nodechip.clickable:hover {
  color: var(--fg);
  border-color: var(--border-default);
  background: var(--surface-3);
}

/* Inline beside the hostname: the base styles make an svg a block, which would stack it below. */
.offline-mark {
  display: inline-block;
  vertical-align: middle;
  color: var(--warn-fg);
  margin-left: var(--space-1);
}
</style>
