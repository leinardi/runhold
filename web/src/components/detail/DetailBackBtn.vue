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
  The ← back control a detail page opens with. Written once because the four detail pages share
  it and the design system draws it as a ghost sm button (kit: btn ghost sm, with the chevron's
  side tightened to var(--space-1-5)), not as bare text.

  Sized to its content: on a page laid out as a flex column it would otherwise stretch across the
  whole row and turn the empty space beside it into a hit area.
-->

<script setup lang="ts">
import { ChevronLeft } from '@lucide/vue'
import { Button } from '@/components/ui/button'

defineProps<{
  label: string
}>()

const emit = defineEmits<{ click: [event: MouseEvent] }>()
</script>

<template>
  <Button
    variant="ghost"
    size="sm"
    class="detail-back-btn"
    @click="emit('click', $event)"
  >
    <ChevronLeft :size="15" />
    {{ label }}
  </Button>
</template>

<style scoped>
.detail-back-btn.detail-back-btn {
  align-self: flex-start;
  padding-left: var(--space-1-5);
}
</style>
