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
import { Layers, WifiOff } from '@lucide/vue'
import type { Service } from '@/api/services'
import { formatDigest } from '@/lib/digest'
import { releaseStatusLabelKey } from '@/lib/releaseStatus'
import Section from '@/components/detail/Section.vue'
import ReleasePanel from '@/components/detail/ReleasePanel.vue'
import ReleaseBadge from '@/components/ReleaseBadge.vue'
import UpdateBadge from '@/components/UpdateBadge.vue'

const props = defineProps<{ service: Service }>()

const { t } = useI18n()

const policySourceLabels: Record<string, string> = {
  label: 'Label',
  inferred: 'Inferred',
  config: 'Config',
  default: 'Default',
}
const policySourceLabel = computed(() => {
  const src = props.service.policySource
  return src ? (policySourceLabels[src] ?? src) : ''
})

// The release answer in one phrase, beside the update state it is deliberately separate from: one
// says whether the tag this workload runs has moved, the other whether a different version exists.
// An unknown status is shown verbatim rather than as a blank row — this build may simply be older
// than the controller that sent it.
const releaseStateLabel = computed(() => {
  const status = props.service.release?.status
  if (!status) return null

  const key = releaseStatusLabelKey(status)

  // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
  return key ? t(key) : status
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
        :from="service.release?.runningTag"
        :to="service.release?.latestMajor"
      />
      <!-- Beside the update badge, never replacing it: one says what Runhold may do to the
           declared reference, the other only what upstream published. Suppressed for
           major-available, where the update badge already names the newer version. -->
      <ReleaseBadge
        v-if="service.updateState !== 'major-available'"
        :release="service.release"
      />
    </template>
    <div class="digest">
      <div class="digline">
        <span class="tag">{{ t('workloads.detail.fields.declaredRef') }}</span>
        <span
          class="hash mono"
          :class="{ faint: !service.imageRef || service.imageRef === '—' }"
        >{{ service.imageRef && service.imageRef !== '—' ? service.imageRef : t('workloads.detail.fields.noDeclaredRef') }}</span>
      </div>
      <div class="digline">
        <span class="tag">{{ t('workloads.detail.fields.running') }}</span>
        <span class="hash mono faint">{{ formatDigest(service.imageDigest) }}</span>
      </div>
      <div
        v-if="service.policySource"
        class="digline"
      >
        <span class="tag">{{ t('workloads.detail.fields.policySource') }}</span>
        <span class="hash faint">{{ policySourceLabel }}</span>
      </div>
      <div
        v-if="service.reason"
        class="digline"
      >
        <span class="tag">{{ t('workloads.detail.fields.reason') }}</span>
        <span class="hash faint">{{ service.reason }}</span>
      </div>
      <div
        v-if="releaseStateLabel"
        class="digline"
      >
        <span class="tag">{{ t('workloads.detail.fields.releaseState') }}</span>
        <span class="hash faint">{{ releaseStateLabel }}</span>
      </div>
    </div>
    <ReleasePanel :release="service.release" />
    <div
      class="scope"
      style="margin-top: var(--space-3-5)"
    >
      <WifiOff
        :size="14"
        style="color: var(--ok); flex: none; margin-top: 1px"
      />
      {{ t('workloads.detail.iacNote') }}
    </div>
  </Section>
</template>

<style scoped src="./detailSection.css"></style>

<style scoped>
.digest {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}

.digline {
  display: flex;
  align-items: baseline;
  gap: var(--space-2-5);
}

.digline .tag {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
  white-space: nowrap;
  min-width: 80px;
}

.digline .hash {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  color: var(--fg-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
