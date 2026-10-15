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
import type { Container } from '@/api/containers'
import type { Service } from '@/api/services'
import Section from '@/components/detail/Section.vue'
import KV from '@/components/detail/KV.vue'
import ReleasePanel from '@/components/detail/ReleasePanel.vue'
import UpdateBadge from '@/components/UpdateBadge.vue'

const props = defineProps<{
  container: Container
  workloadUpdateState?: NonNullable<Service['updateState']>
  workloadDecision?: NonNullable<Service['decision']>
  workloadReason?: NonNullable<Service['reason']>
  workloadRelease?: NonNullable<Service['release']>
  hasDigestDrift: boolean
}>()

const { t } = useI18n()

// Both come from the inventory row, which the agent fills from the image inspect it already makes;
// a container inspect carries neither. No digests is a real answer — a locally built image has none.
const repoDigests = computed(() => props.container.repoDigests ?? [])

// A full repo digest runs to ~90 characters; the chip keeps the repository and the digest's head,
// and marks the cut only when there was one.
const DIGEST_CHARS = 40
const shortDigest = (digest: string) => (digest.length > DIGEST_CHARS ? `${digest.slice(0, DIGEST_CHARS)}…` : digest)
</script>

<template>
  <Section :title="t('containers.detail.sections.image')">
    <template #icon>
      <Layers :size="16" />
    </template>
    <template
      v-if="workloadUpdateState || hasDigestDrift"
      #right
    >
      <UpdateBadge
        v-if="workloadUpdateState"
        :update-status="workloadUpdateState"
        :decision="workloadDecision"
        :reason="workloadReason"
        :release="workloadRelease"
      />
      <span
        v-if="hasDigestDrift"
        class="update-badge update--warn"
        :title="t('containers.detail.fields.digestDrift')"
      >{{ t('badges.condition.imageDrift.label') }}</span>
    </template>
    <KV
      :rows="[
        { k: t('containers.detail.fields.reference'), v: container.imageRef, mono: true },
        { k: t('containers.detail.fields.imageId'), v: container.imageId?.slice(0, 20) ?? null, mono: true },
        { k: t('containers.detail.fields.platform'), v: container.platform ?? null, mono: true },
      ]"
    />
    <ReleasePanel :release="workloadRelease" />
    <div
      v-if="repoDigests.length"
      class="digest-list"
    >
      <div class="section-label">
        {{ t('containers.detail.fields.repoDigests') }}
      </div>
      <div class="chiplist">
        <span
          v-for="d in repoDigests"
          :key="d"
          class="speckip"
        >
          <span class="ck mono">{{ shortDigest(d) }}</span>
        </span>
      </div>
    </div>
  </Section>
</template>

<style scoped src="./detailSection.css"></style>

<style scoped src="./containerSection.css"></style>

<style scoped>
.digest-list {
  margin-top: var(--space-3);
}
</style>
