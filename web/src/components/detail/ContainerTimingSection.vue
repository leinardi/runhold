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
import { Clock } from '@lucide/vue'
import type { Container } from '@/api/containers'
import { formatUptime, formatUtcStamp } from '@/composables/useTimeFormat'
import Section from '@/components/detail/Section.vue'
import KV from '@/components/detail/KV.vue'

// A running container shows its uptime even when it carries a finish time: the engine keeps the
// last run's FinishedAt across a restart, so a finish time alone does not mean it is stopped.
defineProps<{
  container: Container
  finishedAt?: string | null
}>()

const { t } = useI18n()
</script>

<template>
  <Section :title="t('containers.detail.sections.timing')">
    <template #icon>
      <Clock :size="16" />
    </template>
    <KV
      :rows="[
        { k: t('containers.detail.fields.created'), v: formatUtcStamp(container.createdAt, { seconds: true }), mono: true },
        { k: t('containers.detail.fields.started'), v: formatUtcStamp(container.startedAt, { seconds: true }), mono: true },
        container.status === 'running' && container.startedAt
          ? { k: t('containers.detail.fields.uptime'), v: formatUptime(container.startedAt, { seconds: true }), mono: true }
          : { k: t('containers.detail.fields.finished'), v: formatUtcStamp(finishedAt, { seconds: true }), mono: true },
      ]"
    />
  </Section>
</template>
