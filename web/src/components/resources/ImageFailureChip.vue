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
  ImageFailureChip — the Images table's Failure cell: the check's failure class in words, with the
  registry's own detail on hover, as the prototype's chip carries it. A class newer than this build
  reads verbatim rather than as nothing.
-->

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Image } from '@/api/images'
import { failureClassLabel } from '@/lib/registryFailure'

const props = defineProps<{
  failureClass: NonNullable<Image['failureClass']>
  detail?: Image['failureDetail']
}>()

const { t } = useI18n()

const label = computed(() => failureClassLabel(t, props.failureClass))
</script>

<template>
  <span
    class="failure-chip"
    :title="detail || undefined"
  >{{ label }}</span>
</template>

<style scoped>
.failure-chip {
  display: inline-block;
  padding: 1px var(--space-2);
  border-radius: var(--radius-xs);
  font-size: var(--text-micro);
  font-weight: var(--weight-semibold);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  white-space: nowrap;
  background: var(--danger-bg);
  color: var(--danger);
}
</style>
