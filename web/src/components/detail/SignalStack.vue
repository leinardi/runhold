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
import { useQuery } from '@tanstack/vue-query'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { Server } from '@lucide/vue'
import { listNodes, nodeKeys } from '@/api/nodes'
import { formatRelative } from '@/composables/useTimeFormat'
import ActionBtn from './ActionBtn.vue'
import Signal from './Signal.vue'
import type { DetailSignal } from './workloadSignals'

// A workload detail's state banners. An agent-offline banner leads with when the node last checked
// in and links to it, read off the node list the page has already cached.
defineProps<{ signals: DetailSignal[] }>()

const { t } = useI18n()
const router = useRouter()

const { data: nodes } = useQuery({
  queryKey: nodeKeys.list(),
  queryFn: ({ signal }) => listNodes({}, signal),
})

function nodeNamed(hostname: string) {
  return nodes.value?.find((node) => node.hostname === hostname)
}

function openNode(hostname: string) {
  const node = nodeNamed(hostname)
  if (node) void router.push({ name: 'node-detail', params: { nodeId: node.nodeId } })
}
</script>

<template>
  <div
    v-if="signals.length"
    class="signal-stack"
  >
    <Signal
      v-for="(sig, i) in signals"
      :key="i"
      :variant="sig.variant"
      :title="sig.title"
      :body-title="sig.original"
    >
      <template v-if="sig.node">
        {{ t('workloads.detail.signals.agentOffline.lastContact', { relative: formatRelative(nodeNamed(sig.node)?.lastSeenAt) }) }}
      </template>
      {{ sig.body }}
      <template
        v-if="sig.node && nodeNamed(sig.node)"
        #action
      >
        <ActionBtn
          :icon="Server"
          :label="t('workloads.detail.signals.agentOffline.viewNode')"
          @click="openNode(sig.node)"
        />
      </template>
    </Signal>
  </div>
</template>
