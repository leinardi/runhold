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
import { useI18n } from 'vue-i18n'
import { Cpu, Info } from '@lucide/vue'
import Section from '@/components/detail/Section.vue'
import PortsTable from '@/components/detail/PortsTable.vue'
import NetworksTable from '@/components/detail/NetworksTable.vue'
import MountsTable from '@/components/detail/MountsTable.vue'
import StaleMarker from '@/components/StaleMarker.vue'

defineProps<{
  cpuText: string
  memText: string
  statsStale: boolean
  statsSampledAt?: string | null
  statsNote?: string | null
  ports: Array<{ published?: number | null; target?: number | null; proto?: string | null }>
  networks: Array<{ name: string; ip?: string | null }>
  mounts: Array<{ type?: string | null; src?: string | null; dest?: string | null; ro?: boolean }>
}>()

const { t } = useI18n()
</script>

<template>
  <Section :title="t('workloads.detail.sections.runtime')">
    <template #icon>
      <Cpu :size="16" />
    </template>
    <!-- CPU/Mem: sampled on demand while this page is open (v0.5) -->
    <div class="rt-summary">
      <div class="rt-stat">
        <div class="rk">
          {{ t('workloads.detail.fields.cpuPct') }}
          <StaleMarker
            v-if="statsStale"
            :stale="true"
            :last-seen-at="statsSampledAt"
          />
        </div>
        <div
          class="rv mono"
          :class="{ faint: cpuText === '—' }"
        >
          {{ cpuText }}
        </div>
      </div>
      <div class="rt-stat">
        <div class="rk">
          {{ t('workloads.detail.fields.memUsage') }}
          <StaleMarker
            v-if="statsStale"
            :stale="true"
            :last-seen-at="statsSampledAt"
          />
        </div>
        <div
          class="rv mono"
          :class="{ faint: memText === '—' }"
        >
          {{ memText }}
        </div>
      </div>
      <!-- A count only when there is one: with none, the table below already says so (QA-100). -->
      <div
        v-if="ports.length"
        class="rt-stat"
      >
        <div class="rk">
          {{ t('workloads.detail.fields.ports') }}
        </div>
        <div class="rv mono">
          {{ ports.length }}
        </div>
      </div>
      <div
        v-if="mounts.length"
        class="rt-stat"
      >
        <div class="rk">
          {{ t('workloads.detail.fields.mounts') }}
        </div>
        <div class="rv mono">
          {{ mounts.length }}
        </div>
      </div>
    </div>
    <div
      v-if="statsNote"
      class="spec-note"
      style="margin-bottom: var(--space-3)"
    >
      <Info :size="13" />
      <span>{{ statsNote }}</span>
    </div>
    <div class="rt-grid">
      <div>
        <div class="section-label">
          {{ t('workloads.detail.fields.publishedPorts') }}
        </div>
        <PortsTable :ports="ports" />
      </div>
      <div>
        <div class="section-label">
          {{ t('workloads.detail.fields.networks') }}
        </div>
        <NetworksTable :networks="networks" />
      </div>
      <div class="rt-wide">
        <div class="section-label">
          {{ t('workloads.detail.fields.mounts') }}
        </div>
        <MountsTable :mounts="mounts" />
      </div>
    </div>
  </Section>
</template>

<style scoped src="./detailSection.css"></style>
