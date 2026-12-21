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
  The review preflight for a Compose digest refresh.

  Its own dialog rather than DigestRefreshDialog's: a Swarm refresh writes a resolved digest into a
  service spec Docker then rolls out, while this one starts a child process on somebody's node
  against their own Compose files. Per edge-cases §15.8 the confirmation shows the command rather
  than describing it — and the command shown is the argv the node reported, the same one the 202
  echoes back, so the dialog and the operation cannot describe different things. The command is
  the last of the rows, directly above the verdict that authorizes it.

  A workload with no reported command never opens this dialog (see lib/refreshGate.ts): there would
  be nothing to authorize, and a preflight that said "some command will run" would be the one thing
  a preflight must not be.
-->

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { RefreshCw } from '@lucide/vue'
import type { Workload } from '@/api/workloads'
import { formatDigest } from '@/lib/digest'
import { joinNames } from '@/lib/punctuation'
import ConfirmDialog from '@/components/confirm/ConfirmDialog.vue'
import PreflightRow from '@/components/confirm/PreflightRow.vue'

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
    nodes: joinNames(nodes.value),
  }, instanceCount.value)
  : t('dialogs.composeRefresh.instances', { count: instanceCount.value }, instanceCount.value)))

// Kept as argv elements rather than joined into one string: each element is one argument the child
// process receives, and a joined line would read as a shell command — which this is not, and which
// would invite an operator to paste it somewhere a quoted argument behaves differently.
const command = computed(() => props.workload?.refreshCommand ?? [])
</script>

<template>
  <ConfirmDialog
    :open="open"
    kind="primary"
    :icon="RefreshCw"
    :title="t('dialogs.composeRefresh.title', { name: workload?.name ?? '' })"
    :description="t('dialogs.composeRefresh.description')"
    :confirm-label="t('dialogs.composeRefresh.confirm')"
    @confirm="emit('confirm')"
    @cancel="emit('cancel')"
  >
    <template #preflight>
      <PreflightRow
        :label="t('dialogs.composeRefresh.project')"
        :value="workload?.project ?? '—'"
        mono
      />
      <PreflightRow
        :label="t('dialogs.composeRefresh.instancesLabel')"
        :value="instances"
      />
      <PreflightRow
        :label="t('dialogs.composeRefresh.image')"
        :value="workload?.imageRef || '—'"
        mono
      />
      <PreflightRow
        :label="t('dialogs.digestRefresh.running')"
        :value="formatDigest(workload?.imageDigest)"
        mono
      />
      <PreflightRow
        :label="t('dialogs.confirm.preflight.willHappen')"
        :value="t('dialogs.composeRefresh.willHappen', { count: instanceCount }, instanceCount)"
      />
      <PreflightRow :label="t('dialogs.composeRefresh.commandLabel')">
        <code
          class="cmd"
          data-testid="compose-refresh-command"
        >
          <span
            v-for="(part, index) in command"
            :key="`${index}-${part}`"
          >{{ part }}</span>
        </code>
      </PreflightRow>
    </template>
  </ConfirmDialog>
</template>

<style scoped>
/* The argv wraps rather than scrolling sideways: a refresh command is long, and an operator
   authorizing a child process should not have to scroll to see its last argument. */
.cmd {
  display: flex;
  flex-wrap: wrap;
  gap: 0 var(--space-2);
  padding: var(--space-2) var(--space-2-5);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  background: var(--surface-1);
  color: var(--fg);
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  line-height: var(--lh-relaxed);
  overflow-wrap: anywhere;
}
</style>
