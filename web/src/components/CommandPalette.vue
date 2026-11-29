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
import { computed, nextTick, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Search, ShieldAlert, X } from '@lucide/vue'
import { DialogClose, DialogContent, DialogOverlay, DialogPortal, DialogRoot } from 'reka-ui'
import { useCommandPalette } from '@/composables/useCommandPalette'
import { useCommandRegistry, type CommandCandidate, type CommandGroup } from '@/composables/useCommandRegistry'
import { matchCommands } from '@/lib/commandMatch'
import { useFocusReturn } from '@/composables/useFocusReturn'

const { t } = useI18n()
const { isOpen, close } = useCommandPalette()
const router = useRouter()
const query = ref('')
const selectedIndex = ref(0)
const inputRef = ref<HTMLInputElement | null>(null)

const { candidates } = useCommandRegistry(isOpen)

// Closed without running anything, the palette hands focus back to where it was when it opened, or
// to the page's heading when that has gone (QA-153). A command that ran owns where focus goes next:
// the page it navigated to, or the dialog it opened.
const focusReturn = useFocusReturn()
let ranCommand = false

function onCloseAutoFocus(event: Event) {
  if (!ranCommand) focusReturn.onCloseAutoFocus(event)
}

// The spec's group order (command-search.md), the same order the registry lists candidates in.
const GROUP_ORDER: CommandGroup[] = ['goto', 'workloads', 'containers', 'nodes', 'resources', 'actions', 'events', 'maintenance']

watch(isOpen, (val) => {
  if (!val) return
  ranCommand = false
  focusReturn.capture()
  query.value = ''
  selectedIndex.value = 0
  void nextTick(() => inputRef.value?.focus())
})

watch(query, () => {
  selectedIndex.value = 0
})

const MAX_RESULTS = 9

// The best matches are chosen first, then shown in group order. The list the arrow keys walk and
// Enter reads must be the one on screen, so it is reordered here rather than only when rendered.
const filteredCommands = computed(() => matchCommands(candidates.value, query.value, MAX_RESULTS)
  .map((cmd, rank) => ({ cmd, rank }))
  .sort((left, right) => GROUP_ORDER.indexOf(left.cmd.group) - GROUP_ORDER.indexOf(right.cmd.group) || left.rank - right.rank)
  .map(({ cmd }) => cmd))

const groupedCommands = computed(() => {
  const groups: Array<{ key: CommandGroup; name: string; items: CommandCandidate[] }> = []
  for (const key of GROUP_ORDER) {
    // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
    const name = t(`shell.commandPalette.group.${key}`)
    const items = filteredCommands.value.filter((cmd) => cmd.group === key)
    if (items.length > 0) groups.push({ key, name, items })
  }
  return groups
})

function runCommand(cmd: CommandCandidate) {
  if (cmd.blockedReason) return
  ranCommand = true
  close()
  if (cmd.route) {
    void router.push(cmd.route)
    return
  }
  cmd.run?.()
}

function onKeydown(event: KeyboardEvent) {
  const lastIndex = filteredCommands.value.length - 1
  const keyHandlers: Record<string, () => void> = {
    ArrowDown: () => { event.preventDefault(); selectedIndex.value = Math.min(selectedIndex.value + 1, lastIndex) },
    ArrowUp: () => { event.preventDefault(); selectedIndex.value = Math.max(selectedIndex.value - 1, 0) },
    Enter: () => {
      const selected = filteredCommands.value[selectedIndex.value]
      if (!selected) return
      event.preventDefault()
      runCommand(selected)
    },
    Escape: () => { event.preventDefault(); close() },
  }
  keyHandlers[event.key]?.()
}

function flatIndex(groupIndex: number, itemIndex: number) {
  return groupedCommands.value
    .slice(0, groupIndex)
    .reduce((total, group) => total + group.items.length, itemIndex)
}
</script>

<template>
  <DialogRoot
    :open="isOpen"
    @update:open="(val) => !val && close()"
  >
    <DialogPortal>
      <DialogOverlay class="palette-backdrop" />
      <DialogContent
        class="palette"
        :aria-label="t('shell.commandPalette.ariaLabel')"
        @keydown="onKeydown"
        @close-auto-focus="onCloseAutoFocus"
      >
        <div class="pal-input">
          <Search
            :size="17"
            :stroke-width="1.75"
            class="faint"
            aria-hidden="true"
          />
          <input
            id="pal-input"
            ref="inputRef"
            v-model="query"
            :placeholder="t('shell.commandPalette.searchPlaceholder')"
            :aria-label="t('shell.commandPalette.searchAriaLabel')"
            aria-controls="pal-list"
            role="combobox"
            aria-expanded="true"
            aria-haspopup="listbox"
          >
          <kbd>esc</kbd>
          <!-- Enter here means Close, not the highlighted command: keep it from the palette's own
               Enter handler, which would run that command and cancel this button. -->
          <DialogClose
            class="pal-close"
            :aria-label="t('shell.commandPalette.close')"
            @keydown.enter.stop
          >
            <X
              :size="18"
              aria-hidden="true"
            />
          </DialogClose>
        </div>
        <div
          id="pal-list"
          class="pal-list"
          role="listbox"
        >
          <div
            v-if="filteredCommands.length === 0"
            class="pal-empty"
          >
            {{ t('shell.commandPalette.noMatches', { query }) }}
          </div>

          <div
            v-for="(group, groupIndex) in groupedCommands"
            :key="group.key"
            class="pal-group"
          >
            <div class="pal-gh">
              {{ group.name }}
            </div>
            <button
              v-for="(cmd, itemIndex) in group.items"
              :key="cmd.id"
              class="pal-item"
              :class="{ active: flatIndex(groupIndex, itemIndex) === selectedIndex, blocked: !!cmd.blockedReason }"
              role="option"
              :aria-selected="flatIndex(groupIndex, itemIndex) === selectedIndex"
              :aria-disabled="!!cmd.blockedReason"
              :title="cmd.blockedReason"
              @focus="selectedIndex = flatIndex(groupIndex, itemIndex)"
              @mouseenter="selectedIndex = flatIndex(groupIndex, itemIndex)"
              @click="runCommand(cmd)"
            >
              <component
                :is="cmd.icon"
                :size="15"
                :stroke-width="1.75"
                class="faint"
                aria-hidden="true"
              />
              <span class="pl">{{ cmd.label }}</span>
              <span
                v-if="cmd.blockedReason || cmd.hint"
                class="ph mono"
              >{{ cmd.blockedReason ?? cmd.hint }}</span>
              <span
                v-if="cmd.danger"
                class="pd"
                :title="t('shell.commandPalette.confirmBadge')"
              >
                <ShieldAlert
                  :size="13"
                  aria-hidden="true"
                />{{ t('shell.commandPalette.confirm') }}
              </span>
            </button>
          </div>
        </div>

        <div class="pal-foot">
          <span class="pal-kbd-hint"><kbd>↑</kbd><kbd>↓</kbd> {{ t('shell.commandPalette.footer.navigate') }}</span>
          <span class="pal-kbd-hint"><kbd>↵</kbd> {{ t('shell.commandPalette.footer.select') }}</span>
          <span class="faint">{{ t('shell.commandPalette.destructiveNote') }}</span>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
