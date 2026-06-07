<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Compass } from '@lucide/vue'
import EmptyState from '@/components/EmptyState.vue'

const { t } = useI18n()
</script>

<template>
  <div class="not-found-page">
    <EmptyState
      :heading="t('shell.notFound.heading')"
      :body="t('shell.notFound.body')"
      :cta-label="t('shell.notFound.cta')"
      cta-to="/"
    >
      <template #icon>
        <Compass
          :size="24"
          :stroke-width="1.75"
        />
      </template>
    </EmptyState>
  </div>
</template>

<style scoped>
.not-found-page {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: calc(100vh - 120px);
}
</style>
