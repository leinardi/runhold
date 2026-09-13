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
import { Tags } from '@lucide/vue'
import Section from '@/components/detail/Section.vue'
import ChipList from '@/components/detail/ChipList.vue'

defineProps<{
  labels: Record<string, string>
  envNames: string[]
  configNames: string[]
  secretNames: string[]
}>()

const { t } = useI18n()
</script>

<template>
  <Section :title="t('workloads.detail.sections.configuration')">
    <template #icon>
      <Tags :size="16" />
    </template>
    <div class="section-label">
      {{ t('workloads.detail.config.labelsHeading') }}
    </div>
    <ChipList
      :items="labels"
      kind="label"
      :empty="t('detail.empty.noLabels')"
    />
    <div
      class="section-label"
      style="margin-top: var(--space-3-5)"
    >
      {{ t('workloads.detail.config.envHeading') }} <span class="faint">{{ t('workloads.detail.config.envRedactedNote') }}</span>
    </div>
    <ChipList
      :items="envNames"
      kind="env"
      :redacted="true"
      :empty="t('detail.empty.noEnv')"
    />
    <template v-if="configNames.length || secretNames.length">
      <div
        class="section-label"
        style="margin-top: var(--space-3-5)"
      >
        {{ t('workloads.detail.config.configsSecretsHeading') }} <span class="faint">{{ t('workloads.detail.config.configsSecretsNote') }}</span>
      </div>
      <div class="chiplist">
        <span
          v-for="c in configNames"
          :key="c"
          class="speckip"
        ><span class="ck mono">{{ c }}</span></span>
        <span
          v-for="s in secretNames"
          :key="s"
          class="speckip"
        ><span class="ck mono">{{ s }}</span></span>
      </div>
    </template>
  </Section>
</template>

<style scoped src="./detailSection.css"></style>
