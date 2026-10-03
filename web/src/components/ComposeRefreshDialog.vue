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
  The dangerous-action preflight for a Compose digest refresh.

  Its own dialog rather than DigestRefreshDialog's: a Swarm refresh writes a resolved digest into a
  service spec Docker then rolls out, while this one starts a child process on somebody's node
  against their own Compose files. Per edge-cases §15.8 the confirmation shows the command rather
  than describing it — and the command shown is the argv the node reported, the same one the 202
  echoes back, so the dialog and the operation cannot describe different things.

  A workload with no reported command never opens this dialog (see lib/refreshGate.ts): there would
  be nothing to authorize, and a preflight that said "some command will run" would be the one thing
  a preflight must not be.
-->

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { RefreshCw, ShieldCheck } from '@lucide/vue'
import type { Workload } from '@/api/workloads'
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

const props = defineProps<{
  open: boolean
  workload: Workload | null
}>()

const emit = defineEmits<{
  confirm: []
  cancel: []
}>()

const { t } = useI18n()

// What is running now, which is what `--scale` pins the refresh to. replicasRunning rather than
// replicasDesired: a Compose group has no declared desired count on this side, and the refresh is
// pinned to the instances the node actually reported.
const instanceCount = computed(() => props.workload?.replicasRunning ?? 0)

const nodes = computed(() => props.workload?.nodes ?? [])

const instances = computed(() => (nodes.value.length
  ? t('dialogs.composeRefresh.instancesOnNodes', {
    count: instanceCount.value,
    nodes: nodes.value.join(', '),
  })
  : t('dialogs.composeRefresh.instances', { count: instanceCount.value })))

// Kept as argv elements rather than joined into one string: each element is one argument the child
// process receives, and a joined line would read as a shell command — which this is not, and which
// would invite an operator to paste it somewhere a quoted argument behaves differently.
const command = computed(() => props.workload?.refreshCommand ?? [])
</script>

<template>
  <AlertDialog
    :open="open"
    @update:open="(value) => !value && emit('cancel')"
  >
    <AlertDialogContent class="compose-refresh-dialog">
      <AlertDialogHeader class="dialog-header">
        <div class="dialog-heading">
          <span class="dialog-icon">
            <RefreshCw
              :size="19"
              :stroke-width="1.75"
              aria-hidden="true"
            />
          </span>
          <div>
            <AlertDialogTitle>
              {{ t('dialogs.composeRefresh.title', { name: workload?.name ?? '' }) }}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {{ t('dialogs.composeRefresh.description') }}
            </AlertDialogDescription>
          </div>
        </div>
      </AlertDialogHeader>

      <div class="preflight">
        <div class="pf-row">
          <span class="pf-k">{{ t('dialogs.composeRefresh.project') }}</span>
          <code class="pf-v mono">{{ workload?.project ?? '—' }}</code>
        </div>
        <div class="pf-row">
          <span class="pf-k">{{ t('dialogs.composeRefresh.instancesLabel') }}</span>
          <span class="pf-v">{{ instances }}</span>
        </div>
        <div class="pf-row">
          <span class="pf-k">{{ t('dialogs.composeRefresh.image') }}</span>
          <code class="pf-v mono">{{ workload?.imageRef || '—' }}</code>
        </div>
        <div class="pf-row">
          <span class="pf-k">{{ t('dialogs.digestRefresh.running') }}</span>
          <code class="pf-v mono">{{ formatDigest(workload?.imageDigest) }}</code>
        </div>
        <div class="pf-row">
          <span class="pf-k">{{ t('dialogs.confirm.whatWillHappen.title') }}</span>
          <span class="pf-v">
            {{ t('dialogs.composeRefresh.willHappen', { count: instanceCount }) }}
          </span>
        </div>
      </div>

      <div class="cmd-block">
        <span class="cmd-label">{{ t('dialogs.composeRefresh.commandLabel') }}</span>
        <code
          class="cmd"
          data-testid="compose-refresh-command"
        >
          <span
            v-for="(part, index) in command"
            :key="`${index}-${part}`"
          >{{ part }}</span>
        </code>
      </div>

      <div class="scope-note">
        <ShieldCheck
          :size="14"
          :stroke-width="1.75"
          aria-hidden="true"
        />
        {{ t('dialogs.composeRefresh.scope') }}
      </div>

      <AlertDialogFooter class="dialog-footer">
        <AlertDialogCancel @click="emit('cancel')">
          {{ t('dialogs.confirm.cancel') }}
        </AlertDialogCancel>
        <AlertDialogAction @click="emit('confirm')">
          <RefreshCw :size="14" />
          {{ t('dialogs.composeRefresh.confirm') }}
        </AlertDialogAction>
      </AlertDialogFooter>
    </AlertDialogContent>
  </AlertDialog>
</template>

<style scoped>
/* AlertDialogContent portals its root outside this component's scope attribute. */
:global(.compose-refresh-dialog) {
  width: var(--modal-w);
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
  width: var(--modal-icon);
  height: var(--modal-icon);
  flex: none;
  align-items: center;
  justify-content: center;
  border: 1px solid var(--primary-border);
  border-radius: var(--radius-md);
  color: var(--primary);
  background: var(--primary-bg);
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

.cmd-block {
  display: flex;
  flex-direction: column;
  gap: var(--space-1-5);
  margin: var(--space-3-5) var(--space-5) 0;
}

.cmd-label {
  font-family: var(--font-cond);
  font-size: var(--text-micro);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-faint);
}

/* The argv wraps rather than scrolling sideways: a refresh command is long, and an operator
   authorizing a child process should not have to scroll to see its last argument. */
.cmd {
  display: flex;
  flex-wrap: wrap;
  gap: 0 var(--space-2);
  padding: var(--space-2-5) var(--space-3);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  background: var(--surface-1);
  color: var(--fg);
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  line-height: 1.6;
  overflow-wrap: anywhere;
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
  :global(.compose-refresh-dialog) {
    top: auto;
    bottom: 0;
    max-width: 100vw;
    max-height: 92vh;
    transform: translateX(-50%);
    border-radius: var(--radius-xl) var(--radius-xl) 0 0;
  }

  :global(.compose-refresh-dialog .pf-row) {
    grid-template-columns: 105px minmax(0, 1fr);
  }
}
</style>
