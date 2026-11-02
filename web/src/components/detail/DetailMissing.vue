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
import { SearchX } from '@lucide/vue'
import EmptyState from '@/components/EmptyState.vue'

// The one empty state every detail page shows when what it names cannot be shown: gone (a 404), or
// unreadable just now. The page picks the copy, because only it knows which of the two it is.
defineProps<{
  heading: string
  body: string
  ctaLabel: string
  ctaTo: string
}>()
</script>

<template>
  <EmptyState
    :heading="heading"
    :body="body"
    :cta-label="ctaLabel"
    :cta-to="ctaTo"
  >
    <template #icon>
      <SearchX
        :size="24"
        :stroke-width="1.75"
      />
    </template>
  </EmptyState>
</template>
