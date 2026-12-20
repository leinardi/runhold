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
  The removal preflight for a network, volume, config or secret. Two kinds of block stay apart: the
  server's own refusal (removal unsupported, safety unknown) is a hard block nothing here clears,
  while the runhold.prune.protect label is one an admin may override inside the preflight. A
  decided "in use" never reaches this dialog — the Remove button blocks with its tooltip instead.
-->
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Trash2 } from '@lucide/vue'
import type { RemovalTarget } from '@/composables/useResourceRemoval'
import { formatRelative } from '@/composables/useTimeFormat'
import ConfirmDialog from '@/components/confirm/ConfirmDialog.vue'
import type { ConfirmBlock, PreflightRows } from '@/components/confirm/types'
import { joinNames, joinSentences } from '@/lib/punctuation'

const props = withDefaults(defineProps<{
  open: boolean
  target: RemovalTarget | null
  /** The noun the target's kind reads as ("volume"). */
  kindNoun: string
  canOverride?: boolean
}>(), {
  canOverride: false,
})

const emit = defineEmits<{
  confirm: [overridden: boolean]
  cancel: []
}>()

const { t } = useI18n()

const name = computed(() => props.target?.name ?? '')

const usedBy = computed(() => {
  const target = props.target
  if (!target) return undefined
  // Under `unknown` the consumer list may be missing entries, so it is not read as a settled answer.
  if (target.safeToRemove === 'unknown') return t('resources.removal.usedByUnknown')
  if (!target.usedBy.length) return t('resources.removal.noConsumers')

  return joinNames(target.usedBy.map((consumer) => consumer.name || consumer.id))
})

// Written from the resource's own facts rather than a fixed script: a volume takes its data with
// it, and anything a deployment declares may come back on the next deploy.
const willHappen = computed(() => joinSentences([
  t('resources.removal.happens.removed', { kind: props.kindNoun, name: name.value }),
  props.target?.kind === 'volume' ? t('resources.removal.happens.volumeData') : null,
  t('resources.removal.happens.mayRecreate'),
]))

const preflight = computed<PreflightRows>(() => ({
  usedBy: usedBy.value,
  protectedLabels: props.target?.protectedByLabel ? 'runhold.prune.protect=true' : '—',
  lastSeen: props.target?.lastSeenUsedAt ? formatRelative(props.target.lastSeenUsedAt) : undefined,
  willHappen: willHappen.value,
}))

// Where the action lands: "gone everywhere" and "gone here" are different removals, and an operator
// cannot tell them apart from the resource's name.
const scopeNote = computed(() => (props.target?.scope === 'node'
  ? t('dialogs.confirm.scope.node', { node: props.target.nodeName ?? t('dialogs.confirm.scope.thisNode') })
  : t('dialogs.confirm.scope.cluster')))

const blocked = computed<ConfirmBlock | null>(() => (props.target?.blockedReason
  ? { reason: props.target.blockedReason }
  : null))
const protectBlock = computed<ConfirmBlock | null>(() => (props.target?.protectedByLabel
  ? { reason: t('dialogs.confirm.protect.reason'), remedy: t('dialogs.confirm.protect.remedy') }
  : null))
const override = computed(() => (props.target?.protectedByLabel && props.canOverride
  ? { label: t('dialogs.confirm.removal.overrideLabel'), detail: t('dialogs.confirm.removal.overrideDescription') }
  : null))
</script>

<template>
  <ConfirmDialog
    :open="open"
    kind="danger"
    :icon="Trash2"
    :title="t('resources.removal.title', { kind: kindNoun, name })"
    :description="t('resources.removal.description', { kind: kindNoun, name })"
    :confirm-label="t('resources.removal.confirm')"
    :preflight="preflight"
    :blocked="blocked"
    :protect-block="protectBlock"
    :override="override"
    :note="scopeNote"
    @confirm="(overridden) => emit('confirm', overridden)"
    @cancel="emit('cancel')"
  />
</template>
