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
import { computed } from 'vue'
import { MENU_COLLISION_PADDING } from '@/lib/menu'
import { useI18n } from 'vue-i18n'
import {
  Boxes,
  Copy,
  FileJson,
  RotateCcw,
  ScrollText,
  Server,
  Square,
  SquareTerminal,
  Trash2,
} from '@lucide/vue'
import type { Container } from '@/api/containers'
import type { ContainerActionStates } from '@/composables/useContainerDetailActions'
import { containerStatus } from '@/lib/containerStatus'
import { ownedContainerLabel, ownerType } from '@/components/detail/ownerType'
import { useToast } from '@/composables/useToast'
import ActionBtn from '@/components/detail/ActionBtn.vue'
import DetailActionBar from '@/components/detail/DetailActionBar.vue'
import DetailBackBtn from '@/components/detail/DetailBackBtn.vue'
import DetailMoreBtn from '@/components/detail/DetailMoreBtn.vue'
import CopyableId from '@/components/detail/CopyableId.vue'
import { Button } from '@/components/ui/button'
import StatusBadge from '@/components/StatusBadge.vue'
import HealthPill from '@/components/HealthPill.vue'
import NodeChip from '@/components/NodeChip.vue'
import AgentPill from '@/components/AgentPill.vue'
import DropdownMenu from '@/components/ui/dropdown-menu/DropdownMenu.vue'
import DetailMoreMenuContent from '@/components/detail/DetailMoreMenuContent.vue'
import DropdownMenuItem from '@/components/ui/dropdown-menu/DropdownMenuItem.vue'
import DropdownMenuSeparator from '@/components/ui/dropdown-menu/DropdownMenuSeparator.vue'

const props = defineProps<{
  container: Container | null
  /**
   * The workload that owns this container — a Swarm service or a Compose service — for the
   * breadcrumb and the overflow entry. `project` is set for a Compose parent only.
   */
  parentWorkload: { name: string, project: string | null } | null
  /** The container has not arrived yet, so the title is a skeleton rather than absent. */
  pending: boolean
  agentStatus: 'online' | 'degraded' | 'offline' | 'unknown'
  actions: ContainerActionStates
}>()

const emit = defineEmits<{
  back: []
  openParent: []
  openNode: []
  logs: []
  terminal: []
  restart: []
  stop: []
  inspect: []
  copyId: []
  remove: []
}>()

const { t } = useI18n()
const toast = useToast()

const owner = computed(() => (props.container ? ownerType(props.container) : 'Standalone'))

// The CopyableId in the status line copies itself; this page only says so.
function handleIdCopied() {
  toast.success(t('detail.copied'))
}
</script>

<template>
  <div class="detail-band">
    <div class="crumbs">
      <DetailBackBtn
        :label="t('containers.detail.back')"
        @click="emit('back')"
      />
      <template v-if="parentWorkload">
        <span class="crumb-sep">/</span>
        <Button
          variant="ghost"
          size="sm"
          class="crumb-parent"
          @click="emit('openParent')"
        >
          <Boxes :size="14" />
          <!-- The project as the workloads list prefixes it: recessive, with a faint slash. -->
          <span
            v-if="parentWorkload.project"
            class="crumb-project"
          >{{ parentWorkload.project }} <span class="crumb-project-sep">/</span></span>
          {{ parentWorkload.name }}
        </Button>
      </template>
    </div>

    <div
      v-if="container"
      class="detail-head"
    >
      <div class="dh-main">
        <h1 class="mono ctr-title">
          {{ container.name }}
          <span class="typechip lg">{{ ownedContainerLabel(t, owner) }}</span>
        </h1>
        <div class="wl-substatus">
          <StatusBadge :status="containerStatus(container)" />
          <HealthPill :health="container.healthStatus" />
          <span class="sep">·</span>
          <CopyableId
            :value="container.containerId"
            :short="true"
            @copied="handleIdCopied"
          />
          <span class="sep">·</span>
          <NodeChip
            v-if="container.nodeId"
            :node-id="container.nodeId"
            clickable
            @click="emit('openNode')"
          />
          <AgentPill :status="agentStatus" />
        </div>
      </div>

      <DetailActionBar :label="t('containers.detail.actionsAriaLabel', { name: container.name })">
        <!-- Repeated as the action the mobile bar keeps visible: reading logs changes nothing,
             which is the property a button pinned above the thumb needs. -->
        <template #primary>
          <ActionBtn
            :icon="ScrollText"
            :label="t('containers.detail.action.logs')"
            :disabled="actions.logs.disabled"
            :reason="actions.logs.reason"
            @click="emit('logs')"
          />
        </template>

        <!-- The first two open their refusals rightward, as the workload's do (QA-204). -->
        <span class="detail-actionbar__wide-copy">
          <ActionBtn
            :icon="ScrollText"
            :label="t('containers.detail.action.logs')"
            :disabled="actions.logs.disabled"
            :reason="actions.logs.reason"
            tip-start
            @click="emit('logs')"
          />
        </span>
        <ActionBtn
          :icon="SquareTerminal"
          :label="t('containers.detail.action.terminal')"
          :disabled="actions.terminal.disabled"
          :reason="actions.terminal.reason"
          tip-start
          @click="emit('terminal')"
        />
        <ActionBtn
          :icon="RotateCcw"
          :label="t('containers.detail.action.restart')"
          :disabled="actions.restart.disabled"
          :reason="actions.restart.reason"
          @click="emit('restart')"
        />
        <ActionBtn
          :icon="Square"
          :label="t('containers.detail.action.stop')"
          :disabled="actions.stop.disabled"
          :reason="actions.stop.reason"
          tip-end
          @click="emit('stop')"
        />
        <ActionBtn
          :icon="FileJson"
          :label="t('containers.detail.action.inspect')"
          @click="emit('inspect')"
        />
        <DropdownMenu>
          <DetailMoreBtn :label="t('containers.detail.action.moreActions', { name: container.name })" />
          <DetailMoreMenuContent :collision-padding="MENU_COLLISION_PADDING">
            <DropdownMenuItem @click="emit('copyId')">
              <Copy :size="15" />
              {{ t('containers.detail.action.copyId') }}
            </DropdownMenuItem>
            <DropdownMenuItem
              v-if="parentWorkload"
              @click="emit('openParent')"
            >
              <Boxes :size="15" />
              {{ t('containers.detail.action.openWorkload') }}
            </DropdownMenuItem>
            <DropdownMenuItem
              v-if="container.nodeId"
              @click="emit('openNode')"
            >
              <Server :size="15" />
              {{ t('containers.detail.action.openNode') }}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              class="item-danger"
              :disabled="actions.remove.disabled"
              @click="emit('remove')"
            >
              <Trash2 :size="15" />
              {{ t('containers.detail.action.remove') }}
              <!-- Inline, not a title: the disabled item's pointer-events-none would hide one (QA-88). -->
              <span
                v-if="actions.remove.disabled && actions.remove.reason"
                class="ovf-hint"
              >{{ actions.remove.reason }}</span>
            </DropdownMenuItem>
          </DetailMoreMenuContent>
        </DropdownMenu>
      </DetailActionBar>
    </div>

    <div
      v-else-if="pending"
      class="title-skel"
    />
  </div>
</template>

<style scoped>
.crumb-project {
  color: var(--fg-subtle);
  font-weight: var(--weight-regular);
}

.crumb-project-sep {
  color: var(--fg-faint);
}

.title-skel {
  height: 32px;
  width: 240px;
  background: var(--surface-3);
  border-radius: var(--radius-md);
}

.sep {
  color: var(--fg-faint);
}

.mono {
  font-family: var(--font-mono);
}

.item-danger {
  color: var(--danger-fg);
}

.item-danger:hover {
  background: var(--danger-bg);
}

.typechip {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 var(--space-2);
  border-radius: var(--radius-full);
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  font-weight: var(--weight-semibold);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  background: var(--surface-3);
  border: 1px solid var(--border-default);
  color: var(--fg-muted);
}

.typechip.lg {
  font-size: var(--text-micro);
  height: 22px;
}
</style>
