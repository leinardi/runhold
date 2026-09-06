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

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowRight, RefreshCw, ShieldCheck } from '@lucide/vue'
import type { Service } from '@/api/services'
import { formatDigest } from '@/lib/digest'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'

const props = withDefaults(defineProps<{
  open: boolean
  service: Service | null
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
const resolvedDigest = computed(() => props.service?.remoteDigest ?? props.service?.imageDigest)
const digestsMatch = computed(() => resolvedCached.value && !!props.service?.imageDigest
  && props.service.imageDigest === resolvedDigest.value)
const usedBy = computed(() => props.nodeNames.length
  ? t('dialogs.digestRefresh.taskCountOnNodes', { count: taskCount.value, nodes: props.nodeNames.join(', ') })
  : t('dialogs.digestRefresh.taskCount', { count: taskCount.value }))
const protectedLabels = computed(() => {
  if (!props.force) return props.service?.stackName ? 'com.docker.stack.namespace' : '—'
  if (props.service?.updateState === 'semver-pinned') return t('dialogs.digestRefresh.policy.pinned')
  if (props.service?.reason?.includes('runhold.update=disabled')) return t('dialogs.digestRefresh.policy.disabled')
  return t('dialogs.digestRefresh.policy.monitor')
})
const willHappen = computed(() => props.force
  ? t('dialogs.digestRefresh.forceWillHappen', { count: taskCount.value })
  : t('dialogs.digestRefresh.willHappen', { count: taskCount.value }))
const scope = computed(() => props.force
  ? t('dialogs.digestRefresh.forceScope')
  : t('dialogs.digestRefresh.scope'))
</script>

<template>
  <AlertDialog
    :open="open"
    @update:open="(value) => !value && emit('cancel')"
  >
    <AlertDialogContent class="digest-dialog">
      <AlertDialogHeader class="dialog-header">
        <div class="dialog-heading">
          <span
            class="dialog-icon"
            :class="{ 'dialog-icon--force': force }"
          >
            <RefreshCw
              :size="19"
              :stroke-width="1.75"
              aria-hidden="true"
            />
          </span>
          <div>
            <AlertDialogTitle>{{ title }}</AlertDialogTitle>
            <AlertDialogDescription>{{ description }}</AlertDialogDescription>
          </div>
        </div>
      </AlertDialogHeader>

      <div class="preflight">
        <div class="pf-row">
          <span class="pf-k">{{ t('dialogs.confirm.usedBy.title') }}</span>
          <span class="pf-v">{{ usedBy }}</span>
        </div>
        <div class="pf-row">
          <span class="pf-k">{{ t('dialogs.digestRefresh.protectedLabels') }}</span>
          <code class="pf-v mono">{{ protectedLabels }}</code>
        </div>

        <!-- Service has no structured last-action timestamp; omit Last seen rather than inventing one. -->
        <div class="pf-diff">
          <div class="digline">
            <span class="tag">{{ t('dialogs.digestRefresh.running') }}</span>
            <code class="hash declared">{{ formatDigest(service?.imageDigest) }}</code>
          </div>
          <div class="digline">
            <!-- The arrow lives inside the label, pointing from the label column at the digest the
                 refresh resolved to. -->
            <span class="tag">
              {{ t('dialogs.digestRefresh.resolved') }}
              <span
                class="arrow"
                aria-hidden="true"
              >
                <ArrowRight :size="14" />
              </span>
            </span>
            <code :class="['hash', digestsMatch ? 'same' : 'diff']">
              {{ formatDigest(resolvedDigest) }}
            </code>
          </div>
          <p class="pf-diff-ref">
            {{ t('dialogs.digestRefresh.reference') }}
            <code>{{ service?.imageRef ?? '—' }}</code>
            {{ t('dialogs.digestRefresh.unchanged') }}
          </p>
          <p
            v-if="!resolvedCached"
            class="pf-diff-ref"
          >
            {{ t('dialogs.digestRefresh.resolvedAtExecution') }}
          </p>
        </div>

        <div class="pf-row">
          <span class="pf-k">{{ t('dialogs.confirm.whatWillHappen.title') }}</span>
          <span class="pf-v">{{ willHappen }}</span>
        </div>
        <div class="pf-row">
          <span class="pf-k">{{ t('dialogs.digestRefresh.blocked') }}</span>
          <span class="pf-v ok">{{ t('dialogs.digestRefresh.allowed') }}</span>
        </div>
      </div>

      <div class="scope-note">
        <ShieldCheck
          :size="14"
          :stroke-width="1.75"
          aria-hidden="true"
        />
        {{ scope }}
      </div>

      <AlertDialogFooter class="dialog-footer">
        <AlertDialogCancel @click="emit('cancel')">
          {{ t('dialogs.confirm.cancel') }}
        </AlertDialogCancel>
        <AlertDialogAction
          :variant="force ? 'danger-solid' : 'default'"
          @click="emit('confirm')"
        >
          <RefreshCw :size="14" />
          {{ confirmLabel }}
        </AlertDialogAction>
      </AlertDialogFooter>
    </AlertDialogContent>
  </AlertDialog>
</template>

<style scoped>
/* AlertDialogContent portals its root outside this component's scope attribute. */
:global(.digest-dialog) {
  width: 452px;
  max-width: 92vw;
  max-height: calc(100vh - var(--space-8));
  gap: 0;
  padding: 0;
  overflow-x: hidden;
  overflow-y: auto;
  border-color: var(--border-default);
  border-radius: var(--radius-xl);
  background: var(--surface-2);
  box-shadow: var(--shadow-pop);
}

.dialog-header {
  padding: var(--space-4-5) var(--space-5) var(--space-3-5);
}

.dialog-heading {
  display: flex;
  gap: var(--space-3-5);
  text-align: left;
}

.dialog-icon {
  display: flex;
  width: 36px;
  height: 36px;
  flex: none;
  align-items: center;
  justify-content: center;
  border: 1px solid var(--primary-border);
  border-radius: var(--radius-md);
  color: var(--primary);
  background: var(--primary-bg);
}

.dialog-icon--force {
  border-color: var(--danger-border);
  color: var(--danger-fg);
  background: var(--danger-bg);
}

.dialog-heading :deep(h2) {
  font-size: var(--text-lg);
  font-weight: var(--weight-semibold);
}

.dialog-heading :deep(p) {
  margin-top: var(--space-1);
  color: var(--fg-muted);
  font-size: var(--text-sm);
  line-height: 1.55;
}

.pf-diff-ref code {
  color: var(--fg);
}

.scope-note {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  margin: var(--space-3-5) var(--space-5) 0;
  padding: var(--space-2-5) var(--space-3);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  color: var(--fg-subtle);
  background: var(--surface-1);
  font-size: var(--text-caption);
}

.scope-note svg {
  flex: none;
  color: var(--ok);
}

.dialog-footer {
  gap: var(--space-2-5);
  margin-top: var(--space-3-5);
  padding: var(--space-4) var(--space-5);
}

@media (max-width: 639px) {
  :global(.digest-dialog) {
    top: auto;
    bottom: 0;
    max-width: 100vw;
    max-height: 92vh;
    transform: translateX(-50%);
    border-radius: var(--radius-xl) var(--radius-xl) 0 0;
  }

  :global(.digest-dialog .pf-row) {
    grid-template-columns: 105px minmax(0, 1fr);
  }
}
</style>
