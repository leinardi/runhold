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
  ConnectionLostBanner — danger strip shown when controller is unreachable.
  Danger hue (not amber) per states.md correction in design review 2026-06.
  Mounts in AppShell above topbar; reads from useConnectionState.
-->

<script setup lang="ts">
import { WifiOff } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import RetryCountdown from './RetryCountdown.vue'
import { isReconnecting, isUnreachable, retryAt, retryAttempt } from '@/composables/useConnectionState'

const { t } = useI18n()
</script>

<template>
  <div
    v-if="isUnreachable"
    class="conn-lost"
    role="alert"
    aria-live="assertive"
  >
    <WifiOff
      :size="15"
      class="x"
      aria-hidden="true"
    />
    <span>{{ t('connection.lost') }}</span>
    <RetryCountdown
      v-if="isReconnecting && retryAt !== null"
      :retry-at="retryAt"
      :attempt="retryAttempt"
    />
  </div>
</template>
