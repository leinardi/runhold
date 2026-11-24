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
import { computed, defineAsyncComponent } from 'vue'
import { useI18n } from 'vue-i18n'
import { Loader2 } from '@lucide/vue'
import { Sheet, SheetHeader, SheetTitle, SheetTrigger } from '@/components/ui/sheet'
import AppSheetContent from '@/components/AppSheetContent.vue'
import { useIsCompact } from '@/composables/useMediaQuery'
import { useSwipeDismiss } from '@/composables/useSwipeDismiss'

// xterm.js is the largest dependency the console has, and the panel this tab lives in is mounted by
// the app shell, so a static import would put it in the entry chunk every page loads. Only an open
// terminal needs it.
const TerminalSession = defineAsyncComponent(() => import('@/components/TerminalSession.vue'))

// The terminal tab renders what the panel body holds: the running-task list for a service target,
// the chosen replica and whether the phone replica sheet is open all live in RuntimePanel, which
// loads the tasks; a new target is a fresh panel body, so the choice starts over.
const props = defineProps<{
  open: boolean
  targetType: 'service' | 'container' | 'node' | 'task'
  terminalContainers: { containerId: string; label: string }[]
  terminalTasksLoading: boolean
  terminalTasksError: string | null
  terminalContainerIdResolved: string | null
}>()

const terminalContainerId = defineModel<string | null>('terminalContainerId', { required: true })
const replicaSheetOpen = defineModel<boolean>('replicaSheetOpen', { required: true })

const { t } = useI18n()
const isCompact = useIsCompact()

// The replica picker, on a phone. Closing it is what enters the terminal, so the swipe that
// dismisses a full sheet has to leave the choice untouched — it only closes.
const replicaSwipe = useSwipeDismiss(() => { replicaSheetOpen.value = false })

const selectedReplicaLabel = computed(() =>
  props.terminalContainers.find((option) => option.containerId === terminalContainerId.value)?.label
  ?? t('drawer.terminal.chooseTask'),
)

function selectReplica(containerId: string) {
  terminalContainerId.value = containerId
  replicaSheetOpen.value = false
}
</script>

<template>
  <section
    class="runtime-terminal"
    role="tabpanel"
    :aria-label="t('drawer.terminal.sectionAriaLabel')"
  >
    <template v-if="targetType === 'service'">
      <div
        v-if="terminalTasksLoading"
        class="runtime-state term-empty"
      >
        <Loader2
          :size="16"
          class="spin"
          aria-hidden="true"
        />
        {{ t('drawer.terminal.loadingTasks') }}
      </div>
      <div
        v-else-if="terminalTasksError"
        class="runtime-state runtime-state--error term-empty"
      >
        {{ terminalTasksError }}
      </div>
      <div
        v-else-if="!terminalContainers.length"
        class="runtime-state term-empty"
      >
        {{ t('drawer.terminal.noRunningTask') }}
      </div>
      <!-- viewports.md: "desktop dropdown becomes a full-screen list on mobile; user picks
           the replica, then enters terminal". A select on a phone opens the platform's own
           picker over the terminal, and picking a replica is a decision worth a screen: the
           labels are task names that do not fit a dropdown line. -->
      <div
        v-else-if="terminalContainers.length > 1 && isCompact"
        class="runtime-toolbar term-toolbar"
      >
        <Sheet v-model:open="replicaSheetOpen">
          <SheetTrigger as-child>
            <button
              type="button"
              class="replica-trigger"
            >
              <span class="faint">{{ t('drawer.terminal.taskLabel') }}</span>
              <span class="replica-trigger__value">{{ selectedReplicaLabel }}</span>
            </button>
          </SheetTrigger>
          <!-- Geometry as utilities rather than a scoped rule: the sheet's content is
               teleported to the body and never carries this component's scope id, so a
               scoped selector would match nothing. -->
          <AppSheetContent
            side="bottom"
            class="top-0 h-dvh flex flex-col"
          >
            <SheetHeader
              class="replica-sheet__header"
              v-on="replicaSwipe.handlers"
            >
              <SheetTitle>{{ t('drawer.terminal.chooseTask') }}</SheetTitle>
            </SheetHeader>
            <ul class="replica-list">
              <li
                v-for="option in terminalContainers"
                :key="option.containerId"
              >
                <button
                  type="button"
                  class="replica-list__item"
                  :class="{ 'replica-list__item--active': option.containerId === terminalContainerId }"
                  @click="selectReplica(option.containerId)"
                >
                  {{ option.label }}
                </button>
              </li>
            </ul>
          </AppSheetContent>
        </Sheet>
      </div>
      <div
        v-else-if="terminalContainers.length > 1"
        class="runtime-toolbar term-toolbar"
      >
        <label class="logs-select">
          <span class="faint">{{ t('drawer.terminal.taskLabel') }}</span>
          <select
            v-model="terminalContainerId"
            :aria-label="t('drawer.terminal.taskSelectAriaLabel')"
          >
            <option
              :value="null"
              disabled
            >
              {{ t('drawer.terminal.chooseTask') }}
            </option>
            <option
              v-for="option in terminalContainers"
              :key="option.containerId"
              :value="option.containerId"
            >
              {{ option.label }}
            </option>
          </select>
        </label>
      </div>
      <div
        v-if="terminalContainers.length > 1 && !terminalContainerId"
        class="runtime-state term-empty"
      >
        {{ t('drawer.terminal.chooseTaskPrompt') }}
      </div>
    </template>
    <TerminalSession
      v-if="open && terminalContainerIdResolved"
      :key="terminalContainerIdResolved"
      :container-id="terminalContainerIdResolved"
    />
  </section>
</template>

<style scoped src="./runtimeTab.css"></style>

<style scoped>
/* The replica picker on a phone: a full-screen list rather than a dropdown, per viewports.md. */
.replica-trigger {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  min-height: 44px;
  width: 100%;
  padding: 0 var(--space-3);
  background: var(--surface-2);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  color: var(--fg);
  font-size: var(--text-sm);
  text-align: left;
}

.replica-trigger__value {
  font-family: var(--font-mono);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* The header is the swipe handle, so it takes the whole pointer sequence rather than scrolling. */
.replica-sheet__header {
  touch-action: none;
}

.replica-list {
  list-style: none;
  margin: 0;
  padding: var(--space-3) 0 env(safe-area-inset-bottom, 0px);
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}

.replica-list__item {
  width: 100%;
  min-height: 44px;
  padding: 0 var(--space-3);
  border: 1px solid transparent;
  border-radius: var(--radius-md);
  background: none;
  color: var(--fg);
  font-family: var(--font-mono);
  font-size: var(--text-sm);
  text-align: left;
}

.replica-list__item--active {
  background: var(--surface-2);
  border-color: var(--border-default);
}

.replica-list__item:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: -2px;
}

.runtime-terminal {
  min-height: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
}

.term-toolbar {
  flex-wrap: wrap;
}

.term-empty {
  padding: var(--space-3-5) var(--space-4);
}
</style>
