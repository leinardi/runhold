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
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Layers } from '@lucide/vue'
import type { Service } from '@/api/services'
import type { Workload } from '@/api/workloads'
import type { ActionState } from '@/composables/useWorkloadActionReasons'
import Section from '@/components/detail/Section.vue'
import ImageUpdatePanel from '@/components/detail/ImageUpdatePanel.vue'
import UpdateBadge from '@/components/UpdateBadge.vue'

const props = defineProps<{ service: Service; workload: Workload; refresh: ActionState }>()

const emit = defineEmits<{ refresh: [] }>()

const { t } = useI18n()

const policySourceLabels = computed<Record<string, string>>(() => ({
  label: t('workloads.detail.policySource.label'),
  inferred: t('workloads.detail.policySource.inferred'),
  config: t('workloads.detail.policySource.config'),
  default: t('workloads.detail.policySource.default'),
}))
const policySourceLabel = computed(() => {
  const src = props.service.policySource
  return src ? (policySourceLabels.value[src] ?? src) : ''
})
</script>

<template>
  <Section :title="t('workloads.detail.sections.imageUpdate')">
    <template #icon>
      <Layers :size="16" />
    </template>
    <template #right>
      <UpdateBadge
        :update-status="service.updateState ?? undefined"
        :decision="service.decision ?? undefined"
        :reason="service.reason ?? undefined"
        :release="service.release"
      />
    </template>
    <ImageUpdatePanel
      :image-refs="[service.imageRef]"
      :running-digest="service.imageDigest"
      :digest-source="workload.runningDigests?.length ? 'running' : 'spec'"
      :running-digests="workload.runningDigests"
      :rollout-state="workload.rolloutState"
      :remote-digest="service.remoteDigest"
      :update-state="service.updateState"
      :decision="service.decision"
      :reason="service.reason"
      :release="service.release"
      :refresh="refresh"
      :refresh-unavailable="workload.refreshBlockedReason"
      @refresh="emit('refresh')"
    >
      <div
        v-if="service.policySource"
        class="digline"
      >
        <span class="tag">{{ t('workloads.detail.fields.policySource') }}</span>
        <span class="hash declared">{{ policySourceLabel }}</span>
      </div>
    </ImageUpdatePanel>
  </Section>
</template>
