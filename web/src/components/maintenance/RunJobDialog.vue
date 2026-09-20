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
  - "Run now", as its confirmation. Three surfaces offer it — the job row, the maintenance page and
  - a job's own detail page — and each had its own copy of the same fourteen bindings. A copy is
  - how one of them comes to describe a prune's blast radius differently from the others, or to
  - keep offering the protect override to a viewer after the others stop.
  -
  - A prune is the only job type that deletes anything, so it is the only one that reads as
  - destructive, states what it will delete, and offers the protect-label override — to an admin,
  - who is the only role the endpoint answers for at all.
  -->

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Job } from '@/api/maintenance'
import { useSession } from '@/composables/useSession'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'

const props = defineProps<{
  open: boolean
  job: Job
}>()

const emit = defineEmits<{
  confirm: [override: boolean]
  cancel: []
}>()

const { t } = useI18n()
const { isAdmin } = useSession()

const isPrune = computed(() => props.job.type === 'prune')
const offersOverride = computed(() => isPrune.value && isAdmin.value)

const description = computed(() => (
  isPrune.value
    ? t('maintenance.dialog.runPruneDescription')
    : t('maintenance.dialog.runDescription', { name: props.job.name })
))

const whatWillHappen = computed(() => (
  isPrune.value
    ? [
        { kind: 'destructive' as const, text: t('dialogs.confirm.whatWillHappen.jobRunPrune.objectsDeleted') },
        { kind: 'info' as const, text: t('dialogs.confirm.whatWillHappen.jobRunPrune.neverTouches') },
        { kind: 'info' as const, text: t('dialogs.confirm.whatWillHappen.jobRunPrune.auditRecorded') },
      ]
    : null
))
</script>

<template>
  <ConfirmDangerDialog
    :open="open"
    :danger="isPrune"
    :title="t('maintenance.dialog.runTitle', { name: job.name })"
    :description="description"
    :confirm-label="t('maintenance.action.runNow')"
    :what-will-happen="whatWillHappen"
    :opt-in-label="offersOverride ? t('maintenance.dialog.protectOverrideOptInLabel') : undefined"
    :opt-in-description="offersOverride ? t('maintenance.dialog.protectOverrideOptInDescription') : undefined"
    @confirm="(override: boolean) => emit('confirm', override)"
    @cancel="emit('cancel')"
  />
</template>
