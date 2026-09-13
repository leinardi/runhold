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
  ImagesTable — the Images tab's table: one row per image reference, a re-check action per row, and
  the multi-arch sub-table a reference running on several platforms expands into. The page owns the
  rows, their filtering and sort, row focus, the expanded set and the re-check progress; this
  component renders them and reports what was asked for.
-->

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Eye, FileJson, RefreshCw, Loader, Check, Share2 } from '@lucide/vue'
import type { Image } from '@/api/images'
import UpdateBadge from '@/components/UpdateBadge.vue'
import type { ResourceTarget } from '@/components/ResourceDrawer.vue'
import SortTh from '@/components/SortTh.vue'
import TableScrollWrap from '@/components/TableScrollWrap.vue'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import { SHORTCUT_ROW_ATTR } from '@/composables/useListRowFocus'
import type { SortDir } from '@/lib/sortRows'
import { formatBytes } from '@/lib/pruneFormat'
import { releaseStatusLabelKey } from '@/lib/releaseStatus'

/** An image row as the page sorts it: the nested release status lifted to a top-level value. */
type ImageRow = Image & { releaseStatus: string }

/** Where a re-check stands: running, or done and lingering before it can run again. */
export type CheckState = 'running' | 'done'

defineProps<{
  rows: ImageRow[]
  sortKey: string | null
  sortDir: SortDir
  rowTabIndex: (id: string) => number
  expanded: Set<string>
  checkStates: Record<string, CheckState>
}>()

const emit = defineEmits<{
  sort: [key: string, dir: SortDir]
  toggleExpand: [imageRef: string]
  recheck: [imageRef: string]
  open: [target: ResourceTarget, mode: 'consumers' | 'inspect']
}>()

const { t } = useI18n()

// An image's consumers are recorded as ids, which is all /api/images carries — no safety verdict
// either, because an image is never removed from this view. The drawer shows what is known rather
// than inventing names for it.
function imageTarget(img: Image): ResourceTarget {
  return {
    kind: 'image',
    id: img.imageRef,
    name: img.imageRef,
    subline: img.registry,
    consumers: [
      ...(img.usedByServices ?? []).map((id) => ({ type: 'service' as const, id, name: id })),
      ...(img.usedByContainers ?? []).map((id) => ({ type: 'container' as const, id, name: id })),
    ],
  }
}

// The evidence behind the Update verdict. Same-as-running is deliberately quiet; a differing digest
// carries the warn tone the forensics vocabulary uses; and no answer at all — the policy skipped the
// check, or it failed — reads as absent, never as "same".
function remoteDigestCell(img: Image): { text: string, cls: string, title: string } {
  if (!img.remoteDigest) {
    return {
      text: '—',
      cls: 'dg none',
      title: img.failureDetail
        ? t('resources.images.remoteNoneTitle', { reason: img.failureDetail })
        : t('resources.images.remoteNotResolved'),
    }
  }

  const differs = img.remoteDigest !== img.runningDigest

  return {
    text: differs ? img.remoteDigest.slice(0, 19) : t('resources.images.remoteSame'),
    cls: differs ? 'dg diff' : 'dg',
    title: differs
      ? t('resources.images.remoteDiffTitle')
      : t('resources.images.remoteSameTitle'),
  }
}

// The label for a release state, from the same message group every other release surface reads.
// An unknown status is shown verbatim: this build can be older than the controller that sent it.
function releaseLabel(status: string): string {
  const key = releaseStatusLabelKey(status)

  // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
  return key ? t(key) : status
}

// Violet for the states that name a newer version, neutral for the ones that explain why there is
// none: the --release family is release *awareness*, and "detection is off" is not that.
const RELEASE_AVAILABLE_STATES = new Set([
  'patch-available',
  'minor-available',
  'major-available',
])

function releasePillClass(status: string): string {
  return RELEASE_AVAILABLE_STATES.has(status) ? 'pill release' : 'pill neutral'
}
</script>

<template>
  <div class="card resource-table-card">
    <!-- Said once, above the table, rather than on every re-check button: the whole tab is
         read-only, and a check that changed something would be the one thing it must not do. -->
    <div class="res-note">
      <Eye
        :size="14"
        :stroke-width="1.75"
      />
      {{ t('resources.images.monitorOnly') }}
    </div>
    <TableScrollWrap>
      <table class="tbl flip imgtbl">
        <thead>
          <tr>
            <SortTh
              sort-key="imageRef"
              :active-key="sortKey"
              :dir="sortDir"
              @sort="(key, dir) => emit('sort', key, dir)"
            >
              {{ t('resources.images.col.imageRef') }}
            </SortTh>
            <SortTh
              sort-key="registry"
              :active-key="sortKey"
              :dir="sortDir"
              @sort="(key, dir) => emit('sort', key, dir)"
            >
              {{ t('resources.images.col.registry') }}
            </SortTh>
            <SortTh
              sort-key="updateState"
              :active-key="sortKey"
              :dir="sortDir"
              @sort="(key, dir) => emit('sort', key, dir)"
            >
              {{ t('resources.images.col.updateState') }}
            </SortTh>
            <SortTh
              sort-key="releaseStatus"
              :active-key="sortKey"
              :dir="sortDir"
              @sort="(key, dir) => emit('sort', key, dir)"
            >
              {{ t('resources.images.col.release') }}
            </SortTh>
            <SortTh
              sort-key="sizeBytes"
              :active-key="sortKey"
              :dir="sortDir"
              @sort="(key, dir) => emit('sort', key, dir)"
            >
              {{ t('resources.images.col.size') }}
            </SortTh>
            <SortTh
              sort-key="failureClass"
              :active-key="sortKey"
              :dir="sortDir"
              @sort="(key, dir) => emit('sort', key, dir)"
            >
              {{ t('resources.images.col.failureClass') }}
            </SortTh>
            <SortTh
              sort-key="policySource"
              :active-key="sortKey"
              :dir="sortDir"
              @sort="(key, dir) => emit('sort', key, dir)"
            >
              {{ t('resources.images.col.policySource') }}
            </SortTh>
            <SortTh
              sort-key="runningDigest"
              :active-key="sortKey"
              :dir="sortDir"
              @sort="(key, dir) => emit('sort', key, dir)"
            >
              {{ t('resources.images.col.runningDigest') }}
            </SortTh>
            <SortTh
              sort-key="remoteDigest"
              :active-key="sortKey"
              :dir="sortDir"
              @sort="(key, dir) => emit('sort', key, dir)"
            >
              {{ t('resources.images.col.remoteDigest') }}
            </SortTh>
            <SortTh
              sort-key="lastCheckAt"
              :active-key="sortKey"
              :dir="sortDir"
              @sort="(key, dir) => emit('sort', key, dir)"
            >
              {{ t('resources.images.col.lastCheckAt') }}
            </SortTh>
            <th class="num">
              {{ t('resources.images.col.usedBy') }}
            </th>
            <th class="col-actions">
              {{ t('resources.images.col.actions') }}
            </th>
          </tr>
        </thead>
        <tbody>
          <template
            v-for="img in rows"
            :key="img.imageRef"
          >
            <tr
              v-bind="{ [SHORTCUT_ROW_ATTR]: img.imageRef }"
              :tabindex="rowTabIndex(img.imageRef)"
            >
              <th
                scope="row"
                class="rowhead mono"
              >
                <button
                  v-if="img.nodes && img.nodes.length > 1"
                  class="expand-btn"
                  :title="t('resources.images.multiArchTitle', { n: img.nodes.length })"
                  @click.stop="emit('toggleExpand', img.imageRef)"
                >
                  {{ img.imageRef }}
                  <span class="expand-hint faint">{{ expanded.has(img.imageRef) ? t('resources.images.multiArchCollapse', { n: img.nodes.length }) : t('resources.images.multiArchExpand', { n: img.nodes.length }) }}</span>
                </button>
                <span v-else>{{ img.imageRef }}</span>
              </th>
              <td
                :data-label="t('resources.images.col.registry')"
                class="faint"
              >
                {{ img.registry ?? '—' }}
                <TooltipProvider
                  v-if="img.anonymous"
                  :delay-duration="150"
                >
                  <Tooltip>
                    <TooltipTrigger as-child>
                      <span
                        class="label-chip"
                        tabindex="0"
                      >{{ t('resources.images.anonymousLabel') }}</span>
                    </TooltipTrigger>
                    <TooltipContent side="top">
                      {{ t('resources.images.anonymousTooltip') }}
                    </TooltipContent>
                  </Tooltip>
                </TooltipProvider>
              </td>
              <td :data-label="t('resources.images.col.updateState')">
                <UpdateBadge
                  :update-status="img.updateState ?? undefined"
                  :decision="img.decision ?? undefined"
                  :reason="img.reason ?? undefined"
                />
              </td>
              <td :data-label="t('resources.images.col.release')">
                <span
                  v-if="img.releaseStatus"
                  :class="releasePillClass(img.releaseStatus)"
                >
                  <span class="d" />
                  {{ releaseLabel(img.releaseStatus) }}
                </span>
                <span
                  v-else
                  class="faint"
                >—</span>
              </td>
              <td
                :data-label="t('resources.images.col.size')"
                class="num faint"
              >
                <!-- Absent is not zero: nothing has sized this reference, and a 0 B here would
                     claim an empty image. -->
                {{ img.sizeBytes == null ? '—' : formatBytes(img.sizeBytes) }}
              </td>
              <td :data-label="t('resources.images.col.failureClass')">
                <span
                  v-if="img.failureClass"
                  class="failure-chip"
                >{{ img.failureClass }}</span>
                <span
                  v-else
                  class="faint"
                >—</span>
              </td>
              <td
                :data-label="t('resources.images.col.policySource')"
                class="faint"
              >
                {{ img.policySource ?? '—' }}
              </td>
              <td
                :data-label="t('resources.images.col.runningDigest')"
                class="mono faint"
              >
                {{ img.runningDigest ? img.runningDigest.slice(0, 19) : '—' }}
              </td>
              <td :data-label="t('resources.images.col.remoteDigest')">
                <span
                  :class="remoteDigestCell(img).cls"
                  :title="remoteDigestCell(img).title"
                >{{ remoteDigestCell(img).text }}</span>
              </td>
              <td :data-label="t('resources.images.col.lastCheckAt')">
                <span
                  v-if="checkStates[img.imageRef] === 'running'"
                  class="lc checking"
                  aria-live="polite"
                >
                  <Loader
                    :size="12"
                    class="m-spin"
                    aria-hidden="true"
                  />{{ t('resources.images.checking') }}
                </span>
                <template v-else-if="img.lastCheckAt">
                  <!-- Toned by the LAST check's outcome, not by whether one ever succeeded: a
                       timestamp that reads as fresh while the check behind it failed is how an
                       operator concludes there is no update when nobody knows. -->
                  <div :class="['lc', { fail: !!img.failureClass }]">
                    {{ new Date(img.lastCheckAt).toLocaleString() }}
                  </div>
                  <div class="last-success-sub">
                    {{ img.lastSuccessAt
                      ? t('resources.images.lastSuccessAtTooltip', { when: new Date(img.lastSuccessAt).toLocaleString() })
                      : t('resources.images.lastSuccessAtNever') }}
                  </div>
                </template>
                <span
                  v-else
                  class="lc none"
                >—</span>
              </td>
              <td
                :data-label="t('resources.images.col.usedBy')"
                class="num faint"
              >
                {{ (img.usedByServices?.length ?? 0) + (img.usedByContainers?.length ?? 0) }}
              </td>
              <td
                :data-label="t('resources.images.col.actions')"
                class="col-actions"
              >
                <div
                  class="qa"
                  role="toolbar"
                  :aria-label="t('resources.actionsForAriaLabel', { name: img.imageRef })"
                >
                  <button
                    v-if="checkStates[img.imageRef] === 'running'"
                    class="iconact is-running"
                    disabled
                    aria-live="polite"
                    :title="t('resources.images.recheckRunning')"
                    :aria-label="t('resources.images.recheckRunningLabel')"
                  >
                    <Loader
                      :size="15"
                      class="m-spin"
                    />
                  </button>
                  <button
                    v-else-if="checkStates[img.imageRef] === 'done'"
                    class="iconact is-done"
                    disabled
                    :title="t('resources.images.recheckDone')"
                    :aria-label="t('resources.images.recheckDone')"
                  >
                    <Check :size="15" />
                  </button>
                  <button
                    v-else
                    class="iconact"
                    :title="img.updateState === 'pinned'
                      ? t('resources.images.recheckPinnedTitle')
                      : t('resources.images.recheckTitle')"
                    :aria-label="t('resources.images.recheck')"
                    @click.stop="emit('recheck', img.imageRef)"
                  >
                    <RefreshCw :size="15" />
                  </button>
                  <button
                    class="iconact"
                    :aria-label="t('resources.action.inspect')"
                    :title="t('resources.action.inspect')"
                    @click.stop="emit('open', imageTarget(img), 'inspect')"
                  >
                    <FileJson :size="15" />
                  </button>
                  <button
                    class="iconact"
                    :aria-label="t('resources.action.showConsumers')"
                    :title="t('resources.action.showConsumers')"
                    @click.stop="emit('open', imageTarget(img), 'consumers')"
                  >
                    <Share2 :size="15" />
                  </button>
                </div>
              </td>
            </tr>
            <!-- Multi-arch expansion row -->
            <tr
              v-if="expanded.has(img.imageRef) && img.nodes && img.nodes.length"
              class="multiarch-row"
            >
              <td
                :data-label="t('resources.images.platforms')"
                :colspan="12"
              >
                <div class="multiarch-wrap">
                  <div
                    v-if="img.indexDigest"
                    class="multiarch-index mono faint"
                  >
                    {{ t('resources.images.indexDigest') }}: {{ img.indexDigest.slice(0, 19) }}
                  </div>
                  <table class="multiarch-tbl">
                    <thead>
                      <tr>
                        <th>{{ t('resources.images.platform') }}</th>
                        <th>{{ t('resources.images.node') }}</th>
                        <th>{{ t('resources.images.digest') }}</th>
                      </tr>
                    </thead>
                    <tbody>
                      <tr
                        v-for="nd in img.nodes"
                        :key="nd.nodeId + nd.platform"
                      >
                        <td class="mono">
                          {{ nd.platform }}
                        </td>
                        <td class="faint">
                          {{ nd.nodeId.slice(0, 12) }}
                        </td>
                        <td class="mono faint">
                          {{ nd.digest ? nd.digest.slice(0, 19) : '—' }}
                        </td>
                      </tr>
                    </tbody>
                  </table>
                </div>
              </td>
            </tr>
          </template>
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

.faint {
  color: var(--fg-faint);
}

.last-success-sub {
  font-size: var(--text-sm);
  color: var(--fg-faint);
}

.mono {
  font-family: var(--font-mono);
}

.resource-table-card {
  overflow: hidden;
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

.failure-chip {
  display: inline-block;
  padding: 1px var(--space-2);
  border-radius: var(--radius-xs);
  font-size: var(--text-micro);
  font-weight: var(--weight-semibold);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  background: var(--danger-bg);
  color: var(--danger);
}

.expand-btn {
  background: none;
  border: none;
  cursor: pointer;
  font: inherit;
  color: inherit;
  padding: 0;
  text-align: left;
}

/* Digest evidence. Same-as-running is quiet on purpose; a differing digest borrows the warn tone
   the forensics vocabulary uses for a diff; and an absent answer is faint, never "same". */
.imgtbl .dg {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  color: var(--fg-muted);
  white-space: nowrap;
}

.imgtbl .dg.diff {
  color: var(--warn-fg);
}

.imgtbl .dg.none {
  color: var(--fg-faint);
}

.imgtbl .lc {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  font-size: var(--text-caption);
  color: var(--fg-subtle);
  white-space: nowrap;
}

.imgtbl .lc.fail {
  color: var(--danger-fg);
}

.imgtbl .lc.none {
  color: var(--fg-faint);
}

.multiarch-row td {
  background: var(--surface-2);
  padding: 0;
}

.multiarch-wrap {
  padding: var(--space-2) var(--space-4);
}

.multiarch-index {
  font-size: var(--text-caption);
  margin-bottom: var(--space-2);
}

.multiarch-tbl {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--text-caption);
}

.multiarch-tbl th,
.multiarch-tbl td {
  padding: 2px var(--space-3);
  text-align: left;
  border-bottom: 1px solid var(--border-subtle);
}

.multiarch-tbl th {
  font-weight: var(--weight-medium);
  color: var(--fg-muted);
}
</style>
