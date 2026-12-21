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
  CheckAllImagesDialog — the confirmation of a re-check of every image (Q-3), opened from the
  command palette's deep link. It runs the same sweep the scheduled check does: one bodyless
  POST /api/images/check, the release pass and the registry diagnostics included. It asks the
  registries and records what they answered; nothing that runs is changed.
-->

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { ScanSearch } from '@lucide/vue'
import ConfirmDialog from '@/components/confirm/ConfirmDialog.vue'
import { checkAllImages } from '@/api/mutations'
import { imageKeys, type ImageCheckSummary } from '@/api/images'
import { serviceKeys } from '@/api/services'
import { workloadKeys } from '@/api/workloads'
import { useMutateWithFeedback } from '@/composables/useMutateWithFeedback'
import { sweepCounts } from '@/lib/imageSweep'

defineProps<{
  open: boolean
}>()

const emit = defineEmits<{
  close: []
}>()

const { t } = useI18n()
const mutateWithFeedback = useMutateWithFeedback()

async function confirm() {
  emit('close')
  let summary: ImageCheckSummary | undefined
  await mutateWithFeedback({
    run: async () => {
      summary = await checkAllImages()
    },
    success: () => {
      const counts = summary ? sweepCounts(summary) : { images: 0, updates: 0, failed: 0 }
      return t('toast.images.checkAllDone', { checked: counts.images, updates: counts.updates, failed: counts.failed }, counts.images)
    },
    // The update badges on the images, the services and the workload cards all read the result.
    invalidate: () => [imageKeys.all, serviceKeys.all, workloadKeys.all],
    errorFallback: () => t('toast.images.checkAllError'),
  })
}
</script>

<template>
  <ConfirmDialog
    :open="open"
    kind="primary"
    :icon="ScanSearch"
    :title="t('resources.images.checkAll.title')"
    :description="t('resources.images.checkAll.description')"
    :confirm-label="t('resources.images.checkAll.confirm')"
    scope="runhold"
    @confirm="confirm"
    @cancel="emit('close')"
  />
</template>
