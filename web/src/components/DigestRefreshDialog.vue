<!--
  - This file is part of Runhold.
  -
  - Copyright (c) 2026 Roberto Leinardi
  -
  - Runhold is free software: you can redistribute it and/or modify
  - it under the terms of the GNU General Public License as published by
  - the Free Software Foundation, either version 3 of the License, or
  - (at your option) any later version.
  -->

<!-- A Swarm digest refresh: a review on the recommended path, or — forced against policy — a
     destructive preflight whose note says the standing policy outlives this one run. -->
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { RefreshCw } from '@lucide/vue'
import type { Service } from '@/api/services'
import { formatDigest } from '@/lib/digest'
import { joinNames } from '@/lib/punctuation'
import ConfirmDialog from '@/components/confirm/ConfirmDialog.vue'
import type { PreflightRows } from '@/components/confirm/types'

// Only the fields the dialog reads, so a Workload card can map itself in as the Dashboard and the
// detail page pass a Service. updateState is widened to a string because a Workload carries it as
// one; the dialog only ever compares it with semver-pinned.
export type DigestRefreshTarget = Pick<Service,
  'name' | 'replicasDesired' | 'replicasRunning' | 'remoteDigest' | 'imageDigest' | 'stackName' | 'reason' | 'imageRef'
> & { updateState?: string | null }

const props = withDefaults(defineProps<{
  open: boolean
  service: DigestRefreshTarget | null
  force?: boolean
  nodeNames?: string[]
}>(), {
  force: false,
  nodeNames: () => [],
})

const emit = defineEmits<{
  confirm: []
  cancel: []
}>()

const { t } = useI18n()

const taskCount = computed(() => props.service?.replicasDesired ?? props.service?.replicasRunning ?? 0)
const title = computed(() => props.force
  ? t('workloads.dialog.forceRefreshTitle', { name: props.service?.name ?? '' })
  : t('workloads.dialog.refreshTitle', { name: props.service?.name ?? '' }))
const description = computed(() => props.force
  ? t('workloads.dialog.forceRefreshDescription')
  : t('workloads.dialog.refreshDescription'))
const confirmLabel = computed(() => props.force
  ? t('workloads.dialog.forceRefreshConfirm')
  : t('workloads.dialog.refreshConfirm'))
const resolvedCached = computed(() => !!props.service?.remoteDigest)
// Only the registry's answer is a resolved digest. With none cached the row says it is resolved at
// execution, rather than labelling the running digest Resolved (QA-158).
const resolvedDigest = computed(() => props.service?.remoteDigest)
const digestsMatch = computed(() => resolvedCached.value && !!props.service?.imageDigest
  && props.service.imageDigest === resolvedDigest.value)
const usedBy = computed(() => props.nodeNames.length
  ? t('dialogs.digestRefresh.taskCountOnNodes', { count: taskCount.value, nodes: joinNames(props.nodeNames) }, taskCount.value)
  : t('dialogs.digestRefresh.taskCount', { count: taskCount.value }, taskCount.value))
const protectedLabels = computed(() => props.service?.stackName ? 'com.docker.stack.namespace' : '—')
// The policy a forced run overrides has its own row: it is not a label (QA-195).
const policy = computed(() => {
  if (!props.force) return undefined
  if (props.service?.updateState === 'semver-pinned') return t('dialogs.digestRefresh.policy.pinned')
  if (props.service?.reason?.includes('runhold.update=disabled')) return t('dialogs.digestRefresh.policy.disabled')
  return t('dialogs.digestRefresh.policy.monitor')
})
const willHappen = computed(() => props.force
  ? t('dialogs.digestRefresh.forceWillHappen', { count: taskCount.value }, taskCount.value)
  : t('dialogs.digestRefresh.willHappen', { count: taskCount.value }, taskCount.value))

// A service has no structured last-action timestamp, so Last seen is omitted rather than invented.
const preflight = computed<PreflightRows>(() => ({
  usedBy: usedBy.value,
  protectedLabels: protectedLabels.value,
  policy: policy.value,
  diff: {
    from: formatDigest(props.service?.imageDigest),
    to: resolvedCached.value ? formatDigest(resolvedDigest.value) : t('dialogs.digestRefresh.atExecution'),
    same: digestsMatch.value,
    reference: props.service?.imageRef ?? '—',
    note: resolvedCached.value ? undefined : t('dialogs.digestRefresh.resolvedAtExecution'),
  },
  willHappen: willHappen.value,
}))
</script>

<template>
  <ConfirmDialog
    :open="open"
    :kind="force ? 'danger' : 'primary'"
    :icon="RefreshCw"
    :title="title"
    :description="description"
    :confirm-label="confirmLabel"
    :preflight="preflight"
    scope="swarm"
    @confirm="emit('confirm')"
    @cancel="emit('cancel')"
  >
    <template
      v-if="force"
      #note
    >
      <b>{{ t('dialogs.digestRefresh.forceNoteLead') }}</b>{{ ' ' }}{{ t('dialogs.digestRefresh.forceNote') }}
    </template>
  </ConfirmDialog>
</template>
