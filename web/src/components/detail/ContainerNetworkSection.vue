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
import { Network } from '@lucide/vue'
import Section from '@/components/detail/Section.vue'
import PortsTable from '@/components/detail/PortsTable.vue'
import NetworksTable from '@/components/detail/NetworksTable.vue'

defineProps<{
  networks: Array<{ name: string; ip?: string | null }>
  publishedPorts: Array<{ published?: number | null; target?: number | null; proto?: string | null }>
  exposedPorts: string[]
}>()

const { t } = useI18n()
</script>

<template>
  <Section :title="t('containers.detail.sections.network')">
    <template #icon>
      <Network :size="16" />
    </template>
    <div class="section-label">
      {{ t('detail.networks.title') }}
    </div>
    <NetworksTable :networks="networks" />
    <!-- Exposed is what the image declares; published is what reaches the host. Both, since a port
         exposed and never published is the usual reason a service is unreachable. -->
    <template v-if="exposedPorts.length">
      <div class="section-label section-label--gap">
        {{ t('detail.ports.exposed') }}
      </div>
      <div class="chiplist">
        <span
          v-for="port in exposedPorts"
          :key="port"
          class="speckip"
        ><span class="ck mono">{{ port }}</span></span>
      </div>
    </template>
    <div class="section-label section-label--gap">
      {{ t('detail.ports.bindings') }}
    </div>
    <PortsTable :ports="publishedPorts" />
  </Section>
</template>

<style scoped src="./detailSection.css"></style>
