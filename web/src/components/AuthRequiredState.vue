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
import { useI18n } from 'vue-i18n'
import { LockKeyhole } from '@lucide/vue'
import EmptyState from '@/components/EmptyState.vue'
import { useConnectionState } from '@/composables/useConnectionState'
import { recoverSession } from '@/composables/useSession'

const { t } = useI18n()
const { authScheme } = useConnectionState()

// Each scheme is signed into somewhere else, so each says where. Basic is the browser's own prompt,
// which the 401 challenge on /api/me brings back; a proxy signs in on its own page, and the probe
// notices by itself; a Bearer-only controller (D-4) cannot be signed into from here at all.
const copy = computed(() => {
  switch (authScheme.value) {
    case 'basic':
      return { body: t('shell.auth.basic'), cta: t('shell.auth.signIn') }
    case 'bearer':
      return { body: t('shell.auth.bearer'), cta: undefined }
    default:
      return { body: t('shell.auth.proxy'), cta: t('shell.auth.checkAgain') }
  }
})
</script>

<template>
  <EmptyState
    class="auth-required"
    :heading="t('shell.auth.heading')"
    heading-tag="h1"
    :body="copy.body"
    :cta-label="copy.cta"
    @cta="recoverSession"
  >
    <template #icon>
      <LockKeyhole
        :size="20"
        :stroke-width="1.75"
      />
    </template>
  </EmptyState>
</template>
