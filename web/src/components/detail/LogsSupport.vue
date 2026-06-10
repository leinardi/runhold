<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { CheckCircle, AlertCircle } from '@lucide/vue'

const props = defineProps<{
  driver?: string | null
  available?: boolean
  blocked?: boolean
}>()

const emit = defineEmits<{ 'open-logs': [] }>()

const { t } = useI18n()

const SUPPORTED_DRIVERS = ['json-file', 'journald', 'local']

function driverAvailable(driver: string | null | undefined): boolean | null {
  if (!driver) return null
  return SUPPORTED_DRIVERS.includes(driver)
}

const logStatus = computed<'available' | 'unsupported' | 'unknown'>(() => {
  const avail = props.available ?? driverAvailable(props.driver)
  if (avail === true) return 'available'
  if (avail === false) return 'unsupported'
  return 'unknown'
})
</script>

<template>
  <div class="logsupport">
    <div class="ls-row">
      <span class="ls-k">{{ t('detail.logs.driver') }}</span>
      <span class="ls-v mono">{{ driver ?? '—' }}</span>
    </div>
    <div class="ls-row">
      <span class="ls-k">{{ t('detail.logs.available') }}</span>
      <span v-if="logStatus === 'available'" class="ls-yes">
        <CheckCircle :size="13" /> {{ t('detail.logs.yes') }}
      </span>
      <span v-else-if="logStatus === 'unsupported'" class="ls-no">
        <AlertCircle :size="13" /> {{ t('detail.logs.no') }}
      </span>
      <span v-else class="ls-v">—</span>
    </div>
    <p v-if="logStatus === 'unsupported' && driver" class="ls-note">{{ t('detail.logs.unsupportedNote', { driver }) }}</p>
    <button v-if="logStatus !== 'unsupported' && !blocked" class="link-btn" @click="emit('open-logs')">
      {{ t('detail.logs.open') }}
    </button>
  </div>
</template>

<style scoped>
.mono { font-family: var(--font-mono); font-size: var(--text-caption); }
</style>
