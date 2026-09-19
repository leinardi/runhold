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
  ResourceDrawer — Inspect and Show consumers, on every Resources tab, in one surface.

  Both actions answer a question about the same object and neither mutates anything, so they are
  two tabs of one panel rather than two unrelated affordances: "what exactly is this" (the daemon's
  inspect document) and "what breaks if I remove it" (who declares it). It shares the drawer chrome
  with RuntimeDrawer, so a resource panel and a workload panel are the same object on screen.

  The consumer list is the one the row's Used by count and safety verdict come from, passed in
  rather than re-derived, so the drawer can never disagree with the row that opened it. It is shown
  even when safety is `unknown`, where it is context rather than a verdict: a possibly-incomplete
  list beside an explicit warning is more use than no list.
-->

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import {
  DialogContent,
  DialogOverlay,
  DialogPortal,
  DialogRoot,
  DialogTitle,
} from 'reka-ui'
import {
  Box,
  Check,
  EyeOff,
  FileCog,
  HardDrive,
  KeyRound,
  Layers,
  Maximize2,
  Minimize2,
  Network,
  X,
} from '@lucide/vue'
import { agentReadKeys } from '@/api/agentReads'
import { inspectNetwork, inspectConfig, inspectSecret } from '@/api/swarmResources'
import { inspectVolume } from '@/api/volumes'
import { getImage, imageKeys } from '@/api/images'
import type { components } from '@/api/types.gen'

type ResourceConsumer = components['schemas']['ResourceConsumer']
type SafeToRemove = components['schemas']['SafeToRemove']

// Local, not exported: useResourceRemoval already exports a ResourceKind for the four objects it
// can remove, and a second exported type of the same name — differing only by including images —
// is the kind of ambiguity that ends with the wrong one imported.
type DrawerKind = 'network' | 'volume' | 'config' | 'secret' | 'image'

export type ResourceTarget = {
  kind: DrawerKind
  // What the API addresses this object by: a Docker ID, a volume name, or an image reference.
  id: string
  name: string
  // Driver or registry — whatever second fact identifies the object at a glance.
  subline?: string
  // Volumes only, and required for them: a volume name identifies a volume only with its node.
  agentId?: string
  consumers: ResourceConsumer[]
  safeToRemove?: SafeToRemove
  unknownReason?: string | null
}

const props = defineProps<{
  target: ResourceTarget | null
  mode: 'consumers' | 'inspect'
}>()

const emit = defineEmits<{ close: [] }>()

const { t } = useI18n()

const KIND_ICON = {
  network: Network,
  volume: HardDrive,
  config: FileCog,
  secret: KeyRound,
  image: Layers,
} as const

const activeTab = ref<'consumers' | 'inspect'>(props.mode)
const fullScreen = ref(false)

const open = computed(() => props.target !== null)

// Reopening on a different object, or through the other action, starts from that action's tab —
// a drawer that reopened on whichever tab was last used would answer a question nobody asked.
watch(
  () => [props.target?.kind, props.target?.id, props.mode] as const,
  () => {
    activeTab.value = props.mode
    fullScreen.value = false
  },
)

const kindLabel = computed(() => {
  switch (props.target?.kind) {
    case 'network': return t('resources.drawer.kind.network')
    case 'volume': return t('resources.drawer.kind.volume')
    case 'config': return t('resources.drawer.kind.config')
    case 'secret': return t('resources.drawer.kind.secret')
    case 'image': return t('resources.drawer.kind.image')
    default: return ''
  }
})

const incomplete = computed(() => props.target?.safeToRemove === 'unknown')

// Fetched only once the Inspect tab is actually shown: an inspect is a round trip to a node, and
// opening the drawer to read the consumer list should not cost one.
const inspectEnabled = computed(() => open.value && activeTab.value === 'inspect')

function fetchInspect(signal: AbortSignal): Promise<Record<string, unknown>> {
  const target = props.target!

  switch (target.kind) {
    case 'network': return inspectNetwork(target.id, signal)
    case 'config': return inspectConfig(target.id, signal)
    case 'secret': return inspectSecret(target.id, signal)
    case 'volume': return inspectVolume(target.id, target.agentId ?? '', signal)
    // Docker has no cluster-wide image inspect — an image lives on each node separately — so this
    // shows Runhold's own record for the reference, and the tab says so.
    default: return getImage(target.id, signal) as Promise<Record<string, unknown>>
  }
}

const inspectKey = computed(() => {
  const target = props.target

  if (!target) return ['resource-inspect', 'none'] as const

  switch (target.kind) {
    // The four agent-backed documents sit under agentReadKeys, outside every list root, so a list
    // invalidation does not re-ask a node. The image branch reads the controller's own record, not
    // a node, and stays where it was.
    case 'network': return agentReadKeys.inspectNetwork(target.id)
    case 'config': return agentReadKeys.inspectConfig(target.id)
    case 'secret': return agentReadKeys.inspectSecret(target.id)
    case 'volume': return agentReadKeys.inspectVolume(target.agentId ?? '', target.id)
    default: return [...imageKeys.all, 'detail', target.id] as const
  }
})

const { data: inspectData, isPending: inspectPending, isError: inspectError } = useQuery({
  queryKey: inspectKey,
  queryFn: ({ signal }) => fetchInspect(signal),
  enabled: inspectEnabled,
  retry: false,
})

const inspectText = computed(() => JSON.stringify(inspectData.value ?? {}, null, 2))

const inspectCommand = computed(() =>
  t('resources.drawer.inspect.command', {
    kind: props.target?.kind ?? '',
    name: props.target?.name ?? '',
  }),
)

const copied = ref(false)
let copyTimer: ReturnType<typeof setTimeout> | undefined

async function copyJson() {
  try {
    await navigator.clipboard.writeText(inspectText.value)
    copied.value = true
    clearTimeout(copyTimer)
    copyTimer = setTimeout(() => { copied.value = false }, 1400)
  } catch {
    copied.value = false
  }
}

// Where a consumer lives. A service is a workload; a standalone container is its own page.
function consumerTo(consumer: ResourceConsumer): string {
  return consumer.type === 'service'
    ? `/workloads/${consumer.id}`
    : `/containers/${consumer.id}`
}
</script>

<template>
  <DialogRoot
    :open="open"
    @update:open="(value) => !value && emit('close')"
  >
    <DialogPortal>
      <DialogOverlay class="runtime-scrim" />
      <DialogContent
        v-if="target"
        :class="['runtime-drawer', { 'runtime-drawer--full': fullScreen }]"
      >
        <div class="runtime-header">
          <component
            :is="KIND_ICON[target.kind]"
            :size="17"
            :stroke-width="1.75"
            class="runtime-header__icon"
            aria-hidden="true"
          />
          <div class="runtime-header__copy">
            <DialogTitle class="runtime-header__title">
              {{ target.name }}
            </DialogTitle>
            <div class="runtime-header__subtitle">
              {{ target.subline ? `${kindLabel} · ${target.subline}` : kindLabel }}
            </div>
          </div>
          <div class="runtime-header__actions">
            <div
              class="runtime-tabs"
              role="tablist"
              :aria-label="t('resources.drawer.tabs.ariaLabel')"
            >
              <button
                class="runtime-tab"
                :class="{ active: activeTab === 'consumers' }"
                type="button"
                role="tab"
                :aria-selected="activeTab === 'consumers'"
                @click="activeTab = 'consumers'"
              >
                {{ t('resources.drawer.tabs.consumers') }}
              </button>
              <button
                class="runtime-tab"
                :class="{ active: activeTab === 'inspect' }"
                type="button"
                role="tab"
                :aria-selected="activeTab === 'inspect'"
                @click="activeTab = 'inspect'"
              >
                {{ t('resources.drawer.tabs.inspect') }}
              </button>
            </div>
            <button
              class="runtime-icon-btn runtime-icon-btn--full"
              type="button"
              :aria-label="fullScreen ? t('drawer.header.exitFullScreen') : t('drawer.header.fullScreen')"
              :aria-pressed="fullScreen"
              @click="fullScreen = !fullScreen"
            >
              <component
                :is="fullScreen ? Minimize2 : Maximize2"
                :size="15"
                aria-hidden="true"
              />
            </button>
            <button
              class="runtime-icon-btn"
              type="button"
              :aria-label="t('drawer.header.close')"
              @click="emit('close')"
            >
              <X
                :size="16"
                aria-hidden="true"
              />
            </button>
          </div>
        </div>

        <section
          v-if="activeTab === 'consumers'"
          class="rescon"
          role="tabpanel"
          :aria-label="t('resources.drawer.tabs.consumers')"
        >
          <p
            v-if="incomplete"
            class="rescon__warn"
          >
            {{ target.unknownReason ?? t('resources.safety.unknownFallback') }}
          </p>

          <template v-if="target.consumers.length">
            <p class="rescon__head">
              {{ t('resources.drawer.consumers.heading', {
                count: target.consumers.length,
                kind: kindLabel.toLowerCase(),
              }, target.consumers.length) }}
            </p>
            <RouterLink
              v-for="consumer in target.consumers"
              :key="consumer.type + ':' + consumer.id"
              class="rescon__row"
              :to="consumerTo(consumer)"
              :aria-label="t('resources.drawer.consumers.openWorkload', { name: consumer.name || consumer.id })"
              @click="emit('close')"
            >
              <component
                :is="consumer.type === 'service' ? Layers : Box"
                :size="15"
                aria-hidden="true"
              />
              <span class="rescon__name">{{ consumer.name || consumer.id }}</span>
              <span class="rescon__type">{{
                consumer.type === 'service'
                  ? t('resources.consumers.typeService')
                  : t('resources.consumers.typeContainer')
              }}</span>
            </RouterLink>
            <p class="rescon__foot">
              {{ t('resources.drawer.consumers.footer') }}
            </p>
          </template>

          <!-- Only stated as an all-clear when the evidence was complete: under `unknown` the list
               may simply be missing entries, and "affects nothing" would be a verdict nobody made. -->
          <div
            v-else-if="!incomplete"
            class="rescon__empty"
          >
            <Check
              :size="16"
              aria-hidden="true"
            />
            <div>
              <p class="rescon__empty-title">
                {{ t('resources.drawer.consumers.emptyTitle') }}
              </p>
              <p class="rescon__empty-body">
                {{ t('resources.drawer.consumers.emptyBody', { name: target.name }) }}
              </p>
            </div>
          </div>
        </section>

        <section
          v-else
          class="resinspect"
          role="tabpanel"
          :aria-label="t('drawer.inspect.sectionAriaLabel')"
        >
          <div class="resinspect__bar">
            <span class="resinspect__cmd">{{ inspectCommand }}</span>
            <button
              class="runtime-copy"
              type="button"
              :disabled="!inspectData"
              @click="copyJson"
            >
              {{ copied ? t('drawer.inspect.copied') : t('drawer.inspect.copyJson') }}
            </button>
          </div>

          <p
            v-if="target.kind === 'secret'"
            class="res-note"
          >
            <EyeOff
              :size="14"
              :stroke-width="1.75"
            />
            {{ t('resources.drawer.inspect.secretNote') }}
          </p>
          <p
            v-else-if="target.kind === 'image'"
            class="res-note"
          >
            <Layers
              :size="14"
              :stroke-width="1.75"
            />
            {{ t('resources.drawer.inspect.imageNote') }}
          </p>

          <p
            v-if="inspectError"
            class="resinspect__msg"
          >
            {{ t('resources.drawer.inspect.error') }}
          </p>
          <p
            v-else-if="inspectPending"
            class="resinspect__msg"
          >
            {{ t('drawer.inspect.loadingShort') }}
          </p>
          <pre
            v-else
            class="resinspect__json"
          >{{ inspectText }}</pre>
        </section>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>

<style scoped>
.rescon {
  flex: 1;
  overflow: auto;
  padding: var(--space-4);
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}

.rescon__head {
  margin: 0;
  font-size: var(--text-caption);
  color: var(--fg-subtle);
}

.rescon__warn {
  margin: 0;
  padding: var(--space-2-5) var(--space-3);
  border: 1px solid var(--warn-border);
  border-radius: var(--radius-md);
  background: var(--warn-bg);
  color: var(--warn-fg);
  font-size: var(--text-sm);
}

.rescon__row {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  padding: var(--space-2-5) var(--space-3);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  background: var(--surface-2);
  color: var(--fg);
  font-size: var(--text-sm);
  text-decoration: none;
}

.rescon__row:hover {
  background: var(--surface-3);
  border-color: var(--border-default);
}

.rescon__row:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 2px;
}

.rescon__name {
  font-weight: var(--weight-semibold);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.rescon__type {
  margin-left: auto;
  font-size: var(--text-micro);
  color: var(--fg-faint);
}

.rescon__foot {
  margin: var(--space-1) 0 0;
  font-size: var(--text-caption);
  color: var(--fg-faint);
}

.rescon__empty {
  display: flex;
  align-items: flex-start;
  gap: var(--space-2-5);
  color: var(--ok-fg);
}

.rescon__empty-title {
  margin: 0;
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
}

.rescon__empty-body {
  margin: var(--space-1) 0 0;
  font-size: var(--text-sm);
  color: var(--fg-muted);
}

.resinspect {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

.resinspect__bar {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  padding: var(--space-2-5) var(--space-4);
  border-bottom: 1px solid var(--border-subtle);
}

.resinspect__cmd {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  color: var(--fg-faint);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.resinspect__bar .runtime-copy {
  margin-left: auto;
}

.resinspect__json {
  flex: 1;
  overflow: auto;
  margin: 0;
  padding: var(--space-4);
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  color: var(--fg);
  white-space: pre-wrap;
  word-break: break-all;
}

.resinspect__msg {
  margin: 0;
  padding: var(--space-4);
  font-size: var(--text-sm);
  color: var(--fg-muted);
}
</style>
