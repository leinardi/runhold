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
}>()

const { t } = useI18n()
</script>

<template>
  <Section :title="t('containers.detail.sections.metadata')">
    <template #icon>
      <Tags :size="16" />
    </template>
    <div class="section-label">
      {{ t('containers.detail.fields.labels') }}
    </div>
    <ChipList
      :items="labels"
      kind="label"
      :empty="t('detail.empty.noLabels')"
    />
    <div class="section-label section-label--gap">
      {{ t('containers.detail.fields.envVars') }}
      <span class="faint">{{ t('containers.detail.fields.envRedacted') }}</span>
    </div>
    <ChipList
      :items="envNames"
      kind="env"
      :redacted="true"
      :empty="t('detail.empty.noEnv')"
    />
  </Section>
</template>

<style scoped src="./detailSection.css"></style>

<style scoped src="./containerSection.css"></style>
