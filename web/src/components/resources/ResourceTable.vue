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
  ResourceTable — the table of one removable resource kind (networks, volumes, configs, secrets),
  drawn from that kind's registry entry in pages/resources/kinds.ts. The page owns the rows, their
  filtering and sort, row focus and what Inspect, Show consumers and Remove open; this component
  only renders the rows it is handed and reports which row an action was taken on.
-->

<script setup lang="ts" generic="Row extends RemovableRow">
import { useI18n } from 'vue-i18n'
import { EyeOff, FileJson, Share2, Shield, Trash2 } from '@lucide/vue'
import SafeToRemoveCell from '@/components/SafeToRemoveCell.vue'
import BlockedBtn from '@/components/BlockedBtn.vue'
import SortTh from '@/components/SortTh.vue'
import TableScrollWrap from '@/components/TableScrollWrap.vue'
import RelTime from '@/components/RelTime.vue'
import { SHORTCUT_ROW_ATTR } from '@/composables/useListRowFocus'
import { useSession } from '@/composables/useSession'
import { formatUtcDate } from '@/composables/useTimeFormat'
import type { SortDir } from '@/lib/sortRows'
import { joinNames } from '@/lib/punctuation'
import type { RemovableKind, RemovableRow } from '@/pages/resources/kinds'

defineProps<{
  kind: Omit<RemovableKind<Row>, 'searchFields'>
  rows: Row[]
  sortKey: string | null
  sortDir: SortDir
  rowTabIndex: (id: string) => number
}>()

const emit = defineEmits<{
  sort: [key: string, dir: SortDir]
  open: [row: Row, mode: 'consumers' | 'inspect']
  remove: [row: Row]
}>()

const { t } = useI18n()
const { isAdmin } = useSession()

// The Used by count is only meaningful when the evidence behind it was complete. Under `unknown`
// the list may be missing entries, so a bare "0" beside an "Unknown" verdict would read as a
// settled answer; show an em dash instead and let the popover carry the detail.
function usedByLabel(row: RemovableRow): string {
  return row.safeToRemove === 'unknown' ? '—' : String(row.usedBy.length)
}

// How many consumer names the Remove tooltip spells out before summarising the rest.
const NAMED_CONSUMERS = 3

// Why the Remove button is disabled, most specific reason first. The resource-level reason is the
// useful answer: an operator who sees "in use" learns something a generic message would hide. The
// protect label is deliberately absent — a protected resource still offers the action, and the
// preflight explains what overriding it would mean.
function removeBlockedReason(row: RemovableRow): string {
  // Role first: a viewer cannot remove anything, whatever the resource's own state says.
  if (!isAdmin.value) return t('common.adminRequired')

  if (!row.removalEligible) {
    return row.removalBlockedReason ?? t('resources.action.removeNotYetAvailable')
  }
  if (row.safeToRemove === 'in-use') {
    const names = row.usedBy.map((consumer) => consumer.name || consumer.id)
    if (names.length) {
      const shown = joinNames(names.slice(0, NAMED_CONSUMERS))
      const rest = names.length - NAMED_CONSUMERS
      return t('resources.action.removeBlockedInUseNamed', {
        names: rest > 0 ? t('resources.consumers.andMore', { names: shown, count: rest }, rest) : shown,
      })
    }
    return t('resources.action.removeBlockedInUse')
  }
  if (row.safeToRemove === 'unknown') return t('resources.action.removeBlockedUnknown')
  return t('resources.action.removeNotYetAvailable')
}

// Who gets the Remove button at all. Only an admin: every removal endpoint is admin-only, so
// offering a viewer a destructive button that ends in a 403 after a full preflight is worse than
// telling them up front why it is unavailable.
//
// A decided "in use" blocks here too, with the consumers named in the tooltip, and so does an object
// the server says Runhold cannot remove at all, with the server's reason: there is nothing to review
// in a preflight that could only say no (layout.md § Alert dialogs). Unknown safety and the protect
// label still open it, where the operator reads the server's own reason — or, for the label, may
// override it.
function canAttemptRemoval(row: RemovableRow): boolean {
  return isAdmin.value && row.removalEligible && row.safeToRemove !== 'in-use'
}
</script>

<template>
  <div class="card resource-table-card">
    <div
      v-if="kind.metadataOnlyNote"
      class="res-note"
    >
      <EyeOff
        :size="14"
        :stroke-width="1.75"
      />
      {{ t('resources.table.secrets.metadataOnly') }}
    </div>
    <TableScrollWrap>
      <table class="tbl flip">
        <thead>
          <tr>
            <template
              v-for="(col, index) in kind.columns"
              :key="index"
            >
              <SortTh
                v-if="'sortKey' in col && col.sortKey"
                :sort-key="col.sortKey"
                :active-key="sortKey"
                :dir="sortDir"
                :numeric="col.cell === 'usedBy'"
                @sort="(key, dir) => emit('sort', key, dir)"
              >
                {{ col.label(t) }}
              </SortTh>
              <th
                v-else-if="col.cell === 'actions'"
                class="col-actions actions-h"
              >
                {{ col.label(t) }}
              </th>
              <th v-else>
                {{ col.label(t) }}
              </th>
            </template>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="row in rows"
            :key="kind.rowId(row)"
            v-bind="{ [SHORTCUT_ROW_ATTR]: kind.rowId(row) }"
            :tabindex="rowTabIndex(kind.rowId(row))"
          >
            <template
              v-for="(col, index) in kind.columns"
              :key="index"
            >
              <th
                v-if="col.cell === 'rowhead'"
                scope="row"
                class="rowhead"
              >
                {{ col.text(row) }}
              </th>
              <td
                v-else-if="col.cell === 'text'"
                :data-label="col.label(t)"
                :class="col.class"
              >
                {{ col.text(row) }}
              </td>
              <td
                v-else-if="col.cell === 'yesNo'"
                :data-label="col.label(t)"
              >
                <span class="subtle">{{ col.flag(row) ? t('common.yes') : t('common.no') }}</span>
              </td>
              <td
                v-else-if="col.cell === 'usedBy'"
                :data-label="col.label(t)"
                class="num"
              >
                <SafeToRemoveCell
                  v-if="col.unknownInCell && row.safeToRemove === 'unknown'"
                  :safe-to-remove="row.safeToRemove"
                  :unknown-reason="row.unknownReason"
                />
                <template v-else>
                  {{ usedByLabel(row) }}
                </template>
              </td>
              <td
                v-else-if="col.cell === 'age'"
                :data-label="col.label(t)"
                class="subtle mono res-age"
              >
                <RelTime :value="col.date(row)" />
              </td>
              <td
                v-else-if="col.cell === 'utcDate'"
                :data-label="col.label(t)"
                class="subtle"
              >
                {{ formatUtcDate(col.date(row)) }}
              </td>
              <td
                v-else-if="col.cell === 'labels'"
                :data-label="col.label(t)"
              >
                <template v-if="col.labels(row).length">
                  <span
                    v-for="l in col.labels(row)"
                    :key="l"
                    class="label-chip mono"
                  >{{ l }}</span>
                </template>
                <span
                  v-else
                  class="subtle"
                >—</span>
              </td>
              <td
                v-else-if="col.cell === 'safeToRemove'"
                :data-label="col.label(t)"
              >
                <SafeToRemoveCell
                  :safe-to-remove="row.safeToRemove"
                  :unknown-reason="row.unknownReason"
                  :removal-eligible="row.removalEligible"
                  :removal-blocked-reason="row.removalBlockedReason"
                />
              </td>
              <td
                v-else-if="col.cell === 'protected'"
                :data-label="col.label(t)"
              >
                <span
                  v-if="col.flag(row)"
                  class="safe no"
                >
                  <Shield :size="13" />
                  {{ t('resources.table.volumes.protectedYes') }}
                </span>
                <span
                  v-else
                  class="subtle"
                >—</span>
              </td>
              <td
                v-else-if="col.cell === 'reclaim'"
                :data-label="col.label(t)"
              >
                <span
                  v-if="col.flag(row)"
                  class="ubadge u-avail"
                >
                  <Trash2 :size="12" />
                  {{ t('resources.table.volumes.reclaimCandidateYes') }}
                </span>
                <span
                  v-else
                  class="subtle"
                >—</span>
              </td>
              <td
                v-else
                :data-label="col.label(t)"
                class="col-actions"
              >
                <div
                  class="qa"
                  role="toolbar"
                  :aria-label="t('resources.actionsForAriaLabel', { name: kind.drawerTarget(row).name })"
                >
                  <button
                    class="iconact"
                    :aria-label="t('resources.action.inspect')"
                    :title="t('resources.action.inspect')"
                    @click="emit('open', row, 'inspect')"
                  >
                    <FileJson :size="15" />
                  </button>
                  <button
                    class="iconact"
                    :aria-label="t('resources.action.showConsumers')"
                    :title="t('resources.action.showConsumers')"
                    @click="emit('open', row, 'consumers')"
                  >
                    <Share2 :size="15" />
                  </button>
                  <button
                    v-if="canAttemptRemoval(row)"
                    class="iconact iconact--danger"
                    :aria-label="t('resources.action.remove')"
                    :title="t('resources.action.remove')"
                    @click="emit('remove', row)"
                  >
                    <Trash2 :size="15" />
                  </button>
                  <BlockedBtn
                    v-else
                    v-slot="{ describedBy }"
                    :reason="removeBlockedReason(row)"
                    tip-end
                  >
                    <button
                      class="iconact"
                      aria-disabled="true"
                      :aria-describedby="describedBy"
                      :aria-label="t('resources.action.remove')"
                    >
                      <Trash2 :size="15" />
                    </button>
                  </BlockedBtn>
                </div>
              </td>
            </template>
          </tr>
        </tbody>
      </table>
    </TableScrollWrap>
  </div>
</template>

<style scoped>
/* A row reached with j/k takes real focus, so it shows the same ring every other focusable surface
   in the console does. Rows are only focusable while the keyboard is walking them (roving
   tabindex), so this never fires for a mouse user. */
.tbl tbody tr:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: -2px;
}

.mono {
  font-family: var(--font-mono);
}

.subtle {
  color: var(--fg-subtle);
}

.resource-table-card {
  overflow: hidden;
}

/* The pinned Actions column keeps a fixed width, so a long resource
   name widens the data columns rather than the three icon buttons beside them. */
.actions-h {
  width: 132px;
}

.label-chip {
  display: inline-flex;
  font-size: var(--text-micro);
  color: var(--fg-muted);
  background: var(--surface-3);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-xs);
  padding: 1px var(--space-1-5);
  margin-right: var(--space-1);
}

.res-path,
.res-age {
  font-size: var(--text-caption);
}

/* A mountpoint, like a 64-hex volume name, has no space to break at; unwrapped, one row pushed
   Used by, Protected and Reclaim candidate past a 1440 px screen (QA-94). */
.res-path,
.rowhead {
  overflow-wrap: anywhere;
}
</style>
