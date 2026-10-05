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
  The three cards that say what a container is and where it runs: Identity, Ownership / source and
  Node context. Their values are controls where the design system makes them so (ContainerDetail.jsx):
  copyable IDs, links to the parent workload and the node, the agent's pill.
-->

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { ArrowUpRight, GitBranch, IdCard, Server } from '@lucide/vue'
import type { Container } from '@/api/containers'
import type { KVRow } from '@/composables/useContainerDetailRows'
import { useToast } from '@/composables/useToast'
import Section from '@/components/detail/Section.vue'
import KV from '@/components/detail/KV.vue'
import CopyableId from '@/components/detail/CopyableId.vue'
import AgentPill from '@/components/AgentPill.vue'

defineProps<{
  container: Container
  identityRows: KVRow[]
  ownershipRows: KVRow[]
  nodeRows: KVRow[]
  nodeLabel: string
  agentStatus: 'online' | 'degraded' | 'offline' | 'unknown'
  /** Named in the Parent workload row, which the rows include only when there is one. */
  parentWorkloadName: string | null
}>()

const emit = defineEmits<{ openNode: [], openParentWorkload: [] }>()

const { t } = useI18n()
const toast = useToast()

// The Full ID row shows as much of the ID as the card has room for; the copy is always whole.
const FULL_ID_CHARS = 24

function idCopied() {
  toast.success(t('detail.copied'))
}
</script>

<template>
  <div class="col-4">
    <Section :title="t('containers.detail.sections.identity')">
      <template #icon>
        <IdCard :size="16" />
      </template>
      <KV :rows="identityRows">
        <template #shortId>
          <CopyableId
            :value="container.containerId"
            short
            :what="t('containers.detail.fields.shortId')"
            @copied="idCopied"
          />
        </template>
        <template #fullId>
          <CopyableId
            :value="container.containerId"
            :chars="FULL_ID_CHARS"
            :what="t('containers.detail.fields.fullId')"
            @copied="idCopied"
          />
        </template>
      </KV>
    </Section>
  </div>

  <div class="col-4">
    <Section :title="t('containers.detail.sections.ownership')">
      <template #icon>
        <GitBranch :size="16" />
      </template>
      <KV :rows="ownershipRows">
        <template #parentWorkload>
          <button
            class="link-btn"
            @click="emit('openParentWorkload')"
          >
            {{ parentWorkloadName }}
            <ArrowUpRight :size="13" />
          </button>
        </template>
      </KV>
    </Section>
  </div>

  <div class="col-4">
    <Section :title="t('containers.detail.sections.node')">
      <template #icon>
        <Server :size="16" />
      </template>
      <KV :rows="nodeRows">
        <template #node>
          <button
            class="link-btn"
            @click="emit('openNode')"
          >
            {{ nodeLabel }}
            <ArrowUpRight :size="13" />
          </button>
        </template>
        <template #agent>
          <AgentPill :status="agentStatus" />
        </template>
      </KV>
    </Section>
  </div>
</template>
